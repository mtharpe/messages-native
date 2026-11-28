package gmclient

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/rs/zerolog"
	"go.mau.fi/util/exhttp"

	"go.mau.fi/mautrix-gmessages/pkg/libgm"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"

	"messages-native/internal/domain"
)

// libgmProtocol adapts *libgm.Client to protocol.
type libgmProtocol struct {
	*libgm.Client
}

var _ protocol = libgmProtocol{}

// httpSettings: libgm's sensible timeouts, system CA roots, TLS 1.2 or newer,
// certificate checks on, and the user's proxy settings (R-TR-1).
func httpSettings() exhttp.ClientSettings {
	settings := exhttp.SensibleClientSettings
	settings.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	settings.InsecureTLS = false
	settings.HTTPProxy = http.ProxyFromEnvironment
	return settings
}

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
