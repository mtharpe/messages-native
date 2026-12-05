package gmclient

import (
	"context"
	"errors"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"

	"go.mau.fi/mautrix-gmessages/pkg/libgm"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"

	"messages-native/internal/domain"
)

// Synthetic, fictional test data only (ADR §10.2): no capture, nothing to scrub.
const (
	canaryQR      = "https://support.google.com/messages/?p=web_computer#?c=CANARY-QR-key-material"
	canaryToken   = `{"tachyon_token":"CANARY-TOKEN-secret","mobile":{"sourceID":"phone-device-1"}}`
	canaryBody    = "CANARY-BODY-hello"
	fakeOutgoing  = "participant-me"
	fakeSIMID     = "sim-1"
	fakeBaseMicro = int64(1_790_000_000_000_000) // a fixed instant, in µs
	// canaryGaiaSession: a Google-account AuthData; Mobile is the account's web
	// device, DestRegID the phone.
	canaryGaiaSession = `{"tachyon_token":"CANARY-TOKEN-secret","mobile":{"sourceID":"account-web-1"},"dest_reg_id":"5f0c3b1e-7a2d-4c11-9e3f-0123456789ab"}`
)

// phone is the shared state of the fake world: what the "phone" holds.
type phone struct {
	mu            sync.Mutex
	conversations []*gmproto.Conversation
	messages      map[string][]*gmproto.Message
	nextID        int
	sent          []*gmproto.SendMessageRequest

	pairOnLogin   bool  // StartLogin is followed by a scan
	connectErr    error // returned by Connect
	sendErr       error // returned by SendMessage
	sendStatus    gmproto.SendMessageResponse_Status
	unpairErr     error
	sessionJSON   atomic.Value  // what MarshalSession returns; default canaryToken
	connectBlock  chan struct{} // when set, Connect waits for it or ctx
	unpairCalls   atomic.Int32
	factoryCalls  atomic.Int32
	networkCalls  atomic.Int32
	setActive     atomic.Int32
	reconnects    atomic.Int32
	refreshes     atomic.Int32
	lastSessionIn atomic.Value // []byte given to the factory
	handlers      []func(any)

	// Google-account pairing.
	gaiaConfigErr error         // returned by FetchConfig
	gaiaStartErr  error         // returned by StartGaiaPairing
	gaiaFinishErr error         // returned by FinishGaiaPairing
	gaiaEmoji     string        // what StartGaiaPairing returns; default "🧹"
	gaiaBlock     chan struct{} // when set, FinishGaiaPairing waits for it or ctx
	jar           map[string]string
	cookiesIn     atomic.Int32 // SetCookies calls

	// Contact photos: the phone answers every GetParticipantThumbnail with
	// these entries as they are (unrequested and oversized ones included).
	thumbs     []*gmproto.GetThumbnailResponse_Thumbnail
	thumbErr   error
	thumbCalls [][]string
}

// setThumbnails scripts the phone's raw photo answer, in map order.
func (ph *phone) setThumbnails(answer map[string][]byte) {
	ph.mu.Lock()
	defer ph.mu.Unlock()
	ph.thumbs = nil
	for id, img := range answer {
		ph.thumbs = append(ph.thumbs, &gmproto.GetThumbnailResponse_Thumbnail{
			Identifier: id, Data: &gmproto.ThumbnailData{ImageBuffer: img},
		})
	}
}

func newPhone() *phone {
	ph := &phone{messages: map[string][]*gmproto.Message{}, pairOnLogin: true, sendStatus: gmproto.SendMessageResponse_SUCCESS}
	for i, name := range []string{"Alex Example", "Sam Sample", "Book club"} {
		convID := "conv-" + string(rune('1'+i))
		contactID := "participant-" + string(rune('a'+i))
		ph.conversations = append(ph.conversations, &gmproto.Conversation{
			ConversationID:       convID,
			Name:                 name,
			LastMessageTimestamp: fakeBaseMicro - int64(i)*int64(time.Hour/time.Microsecond),
			DefaultOutgoingID:    fakeOutgoing,
			IsGroupChat:          i == 2,
			Participants: []*gmproto.Participant{
				{ID: &gmproto.SmallInfo{ParticipantID: fakeOutgoing}, IsMe: true},
				{ID: &gmproto.SmallInfo{ParticipantID: contactID}, FullName: name, ContactID: "contact-" + string(rune('a'+i))},
			},
			LatestMessage: &gmproto.LatestMessage{DisplayContent: "latest"},
		})
		for j := range 3 {
			ph.addMessage(convID, contactID, "message", gmproto.MessageStatusType_INCOMING_COMPLETE,
				fakeBaseMicro-int64(i)*int64(time.Hour/time.Microsecond)-int64(3-j)*int64(time.Minute/time.Microsecond), "")
		}
	}
	return ph
}

func (ph *phone) addMessage(convID, participantID, text string, status gmproto.MessageStatusType, micros int64, tmpID string) *gmproto.Message {
	ph.nextID++
	msg := &gmproto.Message{
		MessageID:      "msg-" + itoa(ph.nextID),
		ConversationID: convID,
		ParticipantID:  participantID,
		Timestamp:      micros,
		TmpID:          tmpID,
		MessageStatus:  &gmproto.MessageStatus{Status: status},
		MessageInfo: []*gmproto.MessageInfo{{Data: &gmproto.MessageInfo_MessageContent{
			MessageContent: &gmproto.MessageContent{Content: text},
		}}},
	}
	ph.messages[convID] = append(ph.messages[convID], msg)
	return msg
}

// push delivers a libgm event to the newest protocol instance's handler.
func (ph *phone) push(evt any) {
	ph.mu.Lock()
	var handler func(any)
	if n := len(ph.handlers); n > 0 {
		handler = ph.handlers[n-1]
	}
	ph.mu.Unlock()
	if handler != nil {
		handler(evt)
	}
}

func (ph *phone) factory(session []byte, handler func(any), _ zerolog.Logger) (protocol, error) {
	ph.factoryCalls.Add(1)
	ph.lastSessionIn.Store(append([]byte(nil), session...))
	if _, err := phoneIDFromSession(session); session != nil && err != nil {
		return nil, domain.ErrSessionCorrupt
	}
	ph.mu.Lock()
	ph.handlers = append(ph.handlers, handler)
	ph.mu.Unlock()
	return &fakeProtocol{phone: ph, handler: handler}, nil
}

// fakeProtocol is one "libgm client" talking to the fake phone.
type fakeProtocol struct {
	phone   *phone
	handler func(any)
}

func (p *fakeProtocol) net() { p.phone.networkCalls.Add(1) }

func (p *fakeProtocol) FetchConfig(context.Context) error { p.net(); return p.phone.gaiaConfigErr }

func (p *fakeProtocol) SetCookies(cookies map[string]string) {
	p.phone.cookiesIn.Add(1)
	p.phone.mu.Lock()
	p.phone.jar = cookies
	p.phone.mu.Unlock()
}

func (p *fakeProtocol) StartGaiaPairing(context.Context, context.Context) (string, gaiaPending, error) {
	p.net()
	if p.phone.gaiaStartErr != nil {
		return "", nil, p.phone.gaiaStartErr
	}
	emoji := p.phone.gaiaEmoji
	if emoji == "" {
		emoji = "🧹"
	}
	return emoji, "pending", nil
}

func (p *fakeProtocol) FinishGaiaPairing(ctx context.Context, pending gaiaPending) error {
	p.net()
	if pending != "pending" {
		return errBoom
	}
	if block := p.phone.gaiaBlock; block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if p.phone.gaiaFinishErr != nil {
		return p.phone.gaiaFinishErr
	}
	// libgm writes the pairing into AuthData; the fake session carries the jar.
	p.phone.mu.Lock()
	jar := p.phone.jar
	p.phone.mu.Unlock()
	session, _ := withJar([]byte(canaryGaiaSession), jar)
	p.phone.sessionJSON.Store(string(session))
	return nil
}

// CookieJar returns a copy of the phone's jar, as libgm's lock-held clone does.
func (p *fakeProtocol) CookieJar() map[string]string {
	p.phone.mu.Lock()
	defer p.phone.mu.Unlock()
	out := make(map[string]string, len(p.phone.jar))
	for name, value := range p.phone.jar {
		out[name] = value
	}
	return out
}

// rotateCookie changes one cookie, as a Google response does, with no event.
func (ph *phone) rotateCookie(name, value string) {
	ph.mu.Lock()
	if ph.jar == nil {
		ph.jar = map[string]string{}
	}
	ph.jar[name] = value
	ph.mu.Unlock()
}

func (p *fakeProtocol) StartLogin(context.Context) (string, error) {
	p.net()
	if p.phone.pairOnLogin {
		go p.handler(pairedSignal{}) // the phone scans the code
	}
	return canaryQR, nil
}

func (p *fakeProtocol) RefreshPhoneRelay() (string, error) {
	p.net()
	p.phone.refreshes.Add(1)
	return canaryQR, nil
}

func (p *fakeProtocol) Connect(ctx context.Context) error {
	p.net()
	if block := p.phone.connectBlock; block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return p.phone.connectErr
}

func (p *fakeProtocol) Reconnect(context.Context) error {
	p.net()
	p.phone.reconnects.Add(1)
	return nil
}

func (p *fakeProtocol) Disconnect() {}

func (p *fakeProtocol) SetActiveSession(context.Context) error {
	p.net()
	p.phone.setActive.Add(1)
	return nil
}

func (p *fakeProtocol) ListConversations(_ context.Context, req *gmproto.ListConversationsRequest) (*gmproto.ListConversationsResponse, error) {
	p.net()
	p.phone.mu.Lock()
	defer p.phone.mu.Unlock()
	convs := append([]*gmproto.Conversation(nil), p.phone.conversations...)
	if int64(len(convs)) > req.GetCount() {
		convs = convs[:req.GetCount()]
	}
	return &gmproto.ListConversationsResponse{Conversations: convs}, nil
}

func (p *fakeProtocol) GetConversation(_ context.Context, convID string) (*gmproto.Conversation, error) {
	p.net()
	p.phone.mu.Lock()
	defer p.phone.mu.Unlock()
	for _, conv := range p.phone.conversations {
		if conv.GetConversationID() == convID {
			return conv, nil
		}
	}
	return nil, events.ErrRequestedEntityNotFound
}

// FetchMessages pages like the phone: newest first, older than the cursor.
func (p *fakeProtocol) FetchMessages(_ context.Context, convID string, count int64, cursor *gmproto.Cursor) (*gmproto.ListMessagesResponse, error) {
	p.net()
	p.phone.mu.Lock()
	defer p.phone.mu.Unlock()
	var page []*gmproto.Message
	for _, msg := range p.phone.messages[convID] {
		if cursor != nil && (msg.GetMessageID() == cursor.GetLastItemID() ||
			time.UnixMicro(msg.GetTimestamp()).UnixMilli() > cursor.GetLastItemTimestamp()) {
			continue
		}
		page = append(page, msg)
	}
	sort.Slice(page, func(i, j int) bool { return page[i].GetTimestamp() > page[j].GetTimestamp() })
	if int64(len(page)) > count {
		page = page[:count]
	}
	return &gmproto.ListMessagesResponse{Messages: page}, nil
}

// SendMessage stores the message and echoes it as the phone does: complete,
// then delivered, carrying the tmp ID.
func (p *fakeProtocol) SendMessage(_ context.Context, req *gmproto.SendMessageRequest) (*gmproto.SendMessageResponse, error) {
	p.net()
	ph := p.phone
	if ph.sendErr != nil {
		return nil, ph.sendErr
	}
	if ph.sendStatus != gmproto.SendMessageResponse_SUCCESS {
		return &gmproto.SendMessageResponse{Status: ph.sendStatus}, nil
	}
	ph.mu.Lock()
	ph.sent = append(ph.sent, req)
	text := req.GetMessagePayload().GetMessagePayloadContent().GetMessageContent().GetContent()
	msg := ph.addMessage(req.GetConversationID(), fakeOutgoing, text,
		gmproto.MessageStatusType_OUTGOING_COMPLETE, fakeBaseMicro+int64(ph.nextID), req.GetTmpID())
	ph.mu.Unlock()
	p.handler(&libgm.WrappedMessage{Message: msg})
	delivered := &gmproto.Message{
		MessageID: msg.GetMessageID(), ConversationID: msg.GetConversationID(), ParticipantID: fakeOutgoing,
		Timestamp: msg.GetTimestamp(), TmpID: msg.GetTmpID(), MessageInfo: msg.GetMessageInfo(),
		MessageStatus: &gmproto.MessageStatus{Status: gmproto.MessageStatusType_OUTGOING_DELIVERED},
	}
	p.handler(&libgm.WrappedMessage{Message: delivered})
	return &gmproto.SendMessageResponse{Status: gmproto.SendMessageResponse_SUCCESS}, nil
}

func (p *fakeProtocol) GetParticipantThumbnail(_ context.Context, ids ...string) (*gmproto.GetThumbnailResponse, error) {
	p.net()
	p.phone.mu.Lock()
	defer p.phone.mu.Unlock()
	p.phone.thumbCalls = append(p.phone.thumbCalls, append([]string(nil), ids...))
	if p.phone.thumbErr != nil {
		return nil, p.phone.thumbErr
	}
	return &gmproto.GetThumbnailResponse{Thumbnail: p.phone.thumbs}, nil
}

func (p *fakeProtocol) Unpair(context.Context) error {
	p.net()
	p.phone.unpairCalls.Add(1)
	return p.phone.unpairErr
}

func (p *fakeProtocol) MarshalSession() ([]byte, error) {
	if data, ok := p.phone.sessionJSON.Load().(string); ok {
		return []byte(data), nil
	}
	return []byte(canaryToken), nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for ; n > 0; n /= 10 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
	}
	return string(digits)
}

// fastTiming keeps protocol delays short so tests stay fast.
var fastTiming = timing{
	now:         time.Now,
	after:       time.After,
	qrLifetime:  20 * time.Millisecond,
	settleDelay: 10 * time.Millisecond,
	cookieCheck: 5 * time.Millisecond,
	takeOver:    testWait,
}

func newTestClient(ph *phone, opts Options) *Client {
	return newClient(opts, ph.factory, fastTiming)
}

var errBoom = errors.New("boom")
