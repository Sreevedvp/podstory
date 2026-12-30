package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/sreevedvp/podstory/go/core"
	"github.com/sreevedvp/podstory/go/core/protocol"
)

const (
	defaultTail  = 200
	maxMessage   = 8 << 10
	writeTimeout = 20 * time.Second
	pingInterval = 25 * time.Second
	// flushPause lets lines collect, so that a busy log does not need one frame
	// for each line.
	flushPause = 40 * time.Millisecond

	// Close code for a login that has ended. Codes from 4000 are for applications.
	closeSignedOut = websocket.StatusCode(4401)
)

// connection is one browser tab.
type connection struct {
	handler   *Handler
	socket    *websocket.Conn
	principal core.Principal
	ctx       context.Context

	mu      sync.Mutex
	streams map[string]*subscription
	ended   bool
	work    sync.WaitGroup
}

type subscription struct{ cancel context.CancelFunc }

func (h *Handler) stream(w http.ResponseWriter, r *http.Request, principal core.Principal) {
	patterns := make([]string, 0, len(h.options.AllowedOrigins))
	for _, origin := range h.options.AllowedOrigins {
		if parsed, err := url.Parse(origin); err == nil && parsed.Host != "" {
			patterns = append(patterns, parsed.Scheme+"://"+parsed.Host)
		}
	}
	// Accept refuses a page from another origin, which the login cookie alone
	// would not stop.
	socket, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: patterns})
	if err != nil {
		return
	}
	defer socket.CloseNow()
	socket.SetReadLimit(maxMessage)

	ctx, cancel := context.WithCancel(r.Context())
	c := &connection{handler: h, socket: socket, principal: principal, ctx: ctx, streams: map[string]*subscription{}}
	defer func() {
		cancel()
		c.work.Wait()
	}()
	c.work.Go(func() { c.keepAlive(r, cancel) })
	c.readMessages()
}

// readMessages runs until the browser leaves or breaks the protocol.
func (c *connection) readMessages() {
	for {
		kind, data, err := c.socket.Read(c.ctx)
		if err != nil {
			return
		}
		if kind != websocket.MessageText {
			c.socket.Close(websocket.StatusUnsupportedData, "text messages only")
			return
		}
		message, err := protocol.DecodeClient(data)
		if err != nil {
			c.send(protocol.Error(message.ID, protocol.CodeBadRequest, err.Error()))
			continue
		}
		if message.Type == protocol.TypeUnsubscribe {
			c.remove(message.ID)
		} else if !c.subscribe(message) {
			c.socket.Close(websocket.StatusPolicyViolation, "the stream id is already in use")
			return
		}
	}
}

// subscribe starts a stream. It returns false if the ID is taken.
func (c *connection) subscribe(message protocol.ClientMessage) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended {
		return true
	}
	if _, taken := c.streams[message.ID]; taken {
		return false
	}
	if len(c.streams) >= c.handler.options.MaxStreams {
		c.work.Go(func() {
			c.send(protocol.Error(message.ID, protocol.CodeTooManyStreams, "Too many logs are open. Close one first."))
		})
		return true
	}
	ctx, cancel := context.WithCancel(c.ctx)
	entry := &subscription{cancel: cancel}
	c.streams[message.ID] = entry
	c.work.Go(func() {
		defer cancel()
		last := c.run(ctx, message)
		// The ID is free again before the browser hears that the stream ended.
		c.mu.Lock()
		if c.streams[message.ID] == entry {
			delete(c.streams, message.ID)
		}
		c.mu.Unlock()
		if last != nil && ctx.Err() == nil {
			c.send(*last)
		}
	})
	return true
}

func (c *connection) remove(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry, found := c.streams[id]; found {
		entry.cancel()
		delete(c.streams, id)
	}
}

// run carries one stream and returns its last message, or nil if the browser
// stopped it.
func (c *connection) run(ctx context.Context, message protocol.ClientMessage) *protocol.ServerMessage {
	options := core.StreamOptions{Tail: defaultTail, Since: message.Since, Previous: message.Previous, Follow: true}
	if message.Tail != nil {
		options.Tail = *message.Tail
	} else if !message.Since.IsZero() {
		options.Tail = -1
	}
	stream, err := c.handler.engine.Open(ctx, c.principal, message.Target, options)
	if err != nil {
		if !errors.Is(err, core.ErrForbidden) && !errors.Is(err, core.ErrNotFound) && ctx.Err() == nil {
			c.handler.options.Logger.Error("could not open a log", "target", message.Target, "error", err)
		}
		answer := protocol.ErrorFor(message.ID, err)
		return &answer
	}
	defer stream.Close()
	for {
		batch, err := stream.Next(ctx)
		if err != nil {
			var end *core.EndError
			if !errors.As(err, &end) {
				return nil
			}
			if end.Err != nil {
				c.handler.options.Logger.Warn("a stream stopped early", "target", message.Target, "error", end)
			}
			answer := protocol.End(message.ID, end.Reason)
			return &answer
		}
		if batch.Skipped > 0 && !c.send(protocol.Gap(message.ID, batch.Skipped)) {
			return nil
		}
		if len(batch.Lines) > 0 && !c.send(protocol.Lines(message.ID, batch.Lines)) {
			return nil
		}
		if len(batch.Lines) < 100 {
			select {
			case <-time.After(flushPause):
			case <-ctx.Done():
				return nil
			}
		}
	}
}

// send writes one message. A browser that accepts nothing for a while is gone.
func (c *connection) send(message protocol.ServerMessage) bool {
	data, err := json.Marshal(message)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(c.ctx, writeTimeout)
	defer cancel()
	return c.socket.Write(ctx, websocket.MessageText, data) == nil
}

// keepAlive notices dead connections and ended logins.
func (c *connection) keepAlive(r *http.Request, cancel context.CancelFunc) {
	ping := time.NewTicker(pingInterval)
	defer ping.Stop()
	session := time.NewTicker(c.handler.options.SessionRecheck)
	defer session.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-ping.C:
			ctx, done := context.WithTimeout(c.ctx, writeTimeout)
			err := c.socket.Ping(ctx)
			done()
			if err != nil {
				cancel()
				return
			}
		case <-session.C:
			principal, err := c.handler.auth.Authenticate(r)
			if err == nil && principal.ID == c.principal.ID {
				continue
			}
			c.signOut()
			cancel()
			return
		}
	}
}

// signOut stops every stream and says why.
func (c *connection) signOut() {
	c.mu.Lock()
	c.ended = true
	ids := make([]string, 0, len(c.streams))
	for id, entry := range c.streams {
		entry.cancel()
		ids = append(ids, id)
	}
	clear(c.streams)
	c.mu.Unlock()
	for _, id := range ids {
		if !c.send(protocol.End(id, core.EndSessionEnded)) {
			return
		}
	}
	c.socket.Close(closeSignedOut, "signed out")
}
