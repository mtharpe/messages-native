package gmclient

import (
	"context"

	"github.com/rs/zerolog"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"
)

// protocol is the part of *libgm.Client that gmclient uses. The real
// implementation is libgmProtocol; tests use a synthetic fake, so the
// contract suite runs offline. Nothing here leaves the package.
type protocol interface {
	FetchConfig(ctx context.Context) error
	StartLogin(ctx context.Context) (qrURL string, err error)
	RefreshPhoneRelay() (qrURL string, err error)
	Connect(ctx context.Context) error
	Reconnect(ctx context.Context) error
	Disconnect()
	SetActiveSession(ctx context.Context) error
	ListConversations(ctx context.Context, req *gmproto.ListConversationsRequest) (*gmproto.ListConversationsResponse, error)
	GetConversation(ctx context.Context, convID string) (*gmproto.Conversation, error)
	FetchMessages(ctx context.Context, convID string, count int64, cursor *gmproto.Cursor) (*gmproto.ListMessagesResponse, error)
	SendMessage(ctx context.Context, req *gmproto.SendMessageRequest) (*gmproto.SendMessageResponse, error)
	// GetParticipantThumbnail asks the phone for contact photos, inline over
	// the paired relay (docs/architecture.md §13.1). It is the only avatar
	// call: never the avatar URL download or the contact-ID variant
	// (R-CO-3, T10).
	GetParticipantThumbnail(ctx context.Context, participantIDs ...string) (*gmproto.GetThumbnailResponse, error)
	// Unpair removes this device from the phone: the Google-account unpair
	// for a Gaia session, the QR unpair otherwise (libgm picks).
	Unpair(ctx context.Context) error
	// MarshalSession serializes the session (local, no network).
	MarshalSession() ([]byte, error)

	// Google-account (Gaia) pairing, docs/architecture.md §14.
	// SetCookies gives a new, unpaired instance the pasted cookies (local).
	SetCookies(cookies map[string]string)
	// StartGaiaPairing asks the phone to pair and returns the emoji to tap.
	// bgCtx bounds the long poll the pairing needs.
	StartGaiaPairing(ctx, bgCtx context.Context) (emoji string, pending gaiaPending, err error)
	// FinishGaiaPairing waits for the tap on the phone.
	FinishGaiaPairing(ctx context.Context, pending gaiaPending) error
	// CookieJar returns a copy of the cookie jar libgm keeps up to date from
	// Google's responses (local, consistent under libgm's lock). Empty for a
	// QR session.
	CookieJar() map[string]string
}

// gaiaPending is an opaque pairing in progress (libgm's *PairingSession).
type gaiaPending any

// pairedSignal is delivered to the event handler when the phone scans the QR.
type pairedSignal struct{}

// protocolFactory builds a protocol from a saved session (nil: a new,
// unpaired one). It must not touch the network. handler receives every libgm
// event plus pairedSignal, on libgm's goroutines, and must not block.
type protocolFactory func(session []byte, handler func(evt any), log zerolog.Logger) (protocol, error)
