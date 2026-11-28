package gmclient

import (
	"sync"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"
)

// route is what SendText needs about a conversation.
type route struct {
	outgoingID   string
	simPayload   *gmproto.SIMPayload // from the conversation itself, if any
	participants map[string]string   // participant ID -> display name
}

// routing keeps, in memory only, the data SendText and conversion need:
// conversation -> outgoing participant, and outgoing participant -> SIM.
type routing struct {
	mu     sync.RWMutex
	routes map[string]route
	sims   map[string]*gmproto.SIMPayload // SIM participant ID -> payload
}

func newRouting() *routing {
	return &routing{routes: map[string]route{}, sims: map[string]*gmproto.SIMPayload{}}
}

// learnConversation records a conversation's routing data.
func (r *routing) learnConversation(conv *gmproto.Conversation) {
	if conv.GetConversationID() == "" {
		return
	}
	names := map[string]string{}
	for _, p := range conv.GetParticipants() {
		if id := p.GetID().GetParticipantID(); id != "" {
			names[id] = participantName(p)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.routes[conv.GetConversationID()] = route{
		outgoingID:   conv.GetDefaultOutgoingID(),
		simPayload:   conv.GetSimCard().GetSIMData().GetSIMPayload(),
		participants: names,
	}
}

// learnSettings records the SIM cards from a Settings event.
func (r *routing) learnSettings(settings *gmproto.Settings) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, sim := range settings.GetSIMCards() {
		if id := sim.GetSIMParticipant().GetID(); id != "" && sim.GetSIMData().GetSIMPayload() != nil {
			r.sims[id] = sim.GetSIMData().GetSIMPayload()
		}
	}
}

func (r *routing) lookup(convID string) (route, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	found, ok := r.routes[convID]
	return found, ok
}

// simFor returns the SIM payload to send from: the SIM of the outgoing
// participant, else the conversation's own SIM, else nil (single-SIM phones).
func (r *routing) simFor(found route) *gmproto.SIMPayload {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if sim, ok := r.sims[found.outgoingID]; ok {
		return sim
	}
	return found.simPayload
}

// senderName resolves a participant's display name in a conversation.
func (r *routing) senderName(convID, participantID string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.routes[convID].participants[participantID]
}

// clear forgets everything (unpair).
func (r *routing) clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.routes = map[string]route{}
	r.sims = map[string]*gmproto.SIMPayload{}
}
