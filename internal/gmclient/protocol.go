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
	Unpair(ctx context.Context) error
	// MarshalSession serializes the session (local, no network).
	MarshalSession() ([]byte, error)
}

// pairedSignal is delivered to the event handler when the phone scans the QR.
type pairedSignal struct{}

// protocolFactory builds a protocol from a saved session (nil: a new,
// unpaired one). It must not touch the network. handler receives every libgm
// event plus pairedSignal, on libgm's goroutines, and must not block.
type protocolFactory func(session []byte, handler func(evt any), log zerolog.Logger) (protocol, error)
