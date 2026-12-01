package gmclient

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"

	"github.com/rs/zerolog"

	"go.mau.fi/mautrix-gmessages/pkg/libgm"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/util"

	"messages-native/internal/domain"
)

// The paired device's name on the phone (Messages › Device pairing) comes
// from libgm's package-level BrowserDetails, sent at pairing; libgm's default
// is "libgm". Set it once, before any pairing, as the mautrix bridge does
// with its device_meta config. Existing pairings keep their old name.
func init() { util.BrowserDetailsMessage.OS = deviceName }

// libgmProtocol adapts *libgm.Client to protocol.
type libgmProtocol struct {
	*libgm.Client
}

var _ protocol = libgmProtocol{}

// newLibgmProtocol builds a libgm client. libgm.NewClient opens no
// connection; the network is first used by FetchConfig, StartLogin or Connect.
func newLibgmProtocol(session []byte, handler func(evt any), log zerolog.Logger) (protocol, error) {
	auth := libgm.NewAuthData()
	if session != nil {
		auth = &libgm.AuthData{}
		if err := json.Unmarshal(session, auth); err != nil {
			// Never wrap the JSON error: it can quote the blob (R-KC-6).
			return nil, domain.ErrSessionCorrupt
		}
		if auth.Browser == nil || auth.RequestCrypto == nil || auth.RefreshKey == nil {
			return nil, domain.ErrSessionCorrupt
		}
	}
	client := libgm.NewClient(auth, nil, log, httpSettings())
	client.SetEventHandler(handler)
	onPaired := func(*gmproto.PairedData) { handler(pairedSignal{}) }
	client.PairCallback.Store(&onPaired)
	return libgmProtocol{Client: client}, nil
}

func (p libgmProtocol) Unpair(ctx context.Context) error { return p.Client.Unpair(ctx) }

func (p libgmProtocol) MarshalSession() ([]byte, error) {
	data, err := json.Marshal(p.Client.AuthData)
	if err != nil {
		return nil, fmt.Errorf("%w: session encoding", domain.ErrProtocol)
	}
	return data, nil
}

func (p libgmProtocol) SetCookies(cookies map[string]string) { p.Client.AuthData.SetCookies(cookies) }

func (p libgmProtocol) StartGaiaPairing(ctx, bgCtx context.Context) (string, gaiaPending, error) {
	emoji, session, err := p.Client.StartGaiaPairing(ctx, bgCtx)
	return emoji, session, err
}

func (p libgmProtocol) FinishGaiaPairing(ctx context.Context, pending gaiaPending) error {
	session, ok := pending.(*libgm.PairingSession)
	if !ok || session == nil {
		return fmt.Errorf("%w: no gaia pairing in progress", domain.ErrInvalidArgument)
	}
	_, err := p.Client.FinishGaiaPairing(ctx, session)
	return err
}

func (p libgmProtocol) CookieJar() map[string]string {
	auth := p.Client.AuthData
	auth.CookiesLock.RLock()
	defer auth.CookiesLock.RUnlock()
	return maps.Clone(auth.Cookies)
}
