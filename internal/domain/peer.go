package domain

import "context"

type peerKey struct{}

// WithPeer notes the address at the other end of the connection itself,
// before a trusted proxy's X-Forwarded-For replaced it with the visitor's.
func WithPeer(ctx context.Context, addr string) context.Context {
	return context.WithValue(ctx, peerKey{}, addr)
}

// Peer is that address ("" when nothing noted one: the request's own
// remote address is then the peer).
func Peer(ctx context.Context) string {
	s, _ := ctx.Value(peerKey{}).(string)
	return s
}
