package remote

import (
	"context"
	"encoding/json"
	"net/http"
)

type PeerAcceptor interface {
	Answer(context.Context, <-chan struct{}, string) (string, error)
}
type signal struct {
	SDP string `json:"sdp"`
}

func (s Server) negotiate(w http.ResponseWriter, r *http.Request) {
	if s.Peers == nil {
		http.NotFound(w, r)
		return
	}
	revoked, ok := s.deviceRevocation(r)
	if !ok {
		Unauthorized(w)
		return
	}
	var offer signal
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&offer) != nil || offer.SDP == "" {
		http.Error(w, "invalid offer", 400)
		return
	}
	answer, err := s.Peers.Answer(r.Context(), revoked, offer.SDP)
	if err != nil {
		http.Error(w, "direct connection unavailable", 503)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(signal{SDP: answer})
}
func (c *Client) ExchangeOffer(ctx context.Context, offer string) (string, error) {
	reply, err := requestJSON[signal](ctx, c, http.MethodPost, "/v1/rtc", signal{SDP: offer}, 64<<10)
	return reply.SDP, err
}
