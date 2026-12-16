package tabs

import (
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/iamcheyan/hoshi/internal/startupdiag"
)

// Shared runs the tab controller once and maintains a separate terminal renderer
// for each connection. Only the workspace owner calls the controller methods.
type Shared struct {
	StartupLog *startupdiag.Log

	listener net.Listener
	token    string
	peers    map[*frontend]struct{}
	focused  *frontend
	native   map[*Session]*frontend
	size     frontendSize
}

func NewShared(listener net.Listener, token string) *Shared {
	return &Shared{listener: listener, token: token, peers: make(map[*frontend]struct{}), native: make(map[*Session]*frontend)}
}

// FrontendCount is available to the controller during Run.
func (s *Shared) FrontendCount() int { return len(s.peers) }

// Close ends the remaining frontend connections after the controller has shut down.
func (s *Shared) Close() {
	_ = s.listener.Close()
	for peer := range s.peers {
		peer.end <- nil
	}
	for peer := range s.peers {
		<-peer.done
	}
}

// FrontendController routes child UI requests back to the native input owner.
type FrontendController interface {
	TakeActions() []ChildAction
}

type ChildAction struct{ Source, Action, Target string }

// PrivateComposer is implemented by workspace hosts with a structured,
// non-PTY submission path for secondary windows.
type PrivateComposer interface {
	SubmitPrompt(id string, session *Session, text string) (<-chan error, error)
	Transcript(id string, session *Session) string
}

type frontendController struct {
	Controller
	active                string
	initialized, detached bool
}

func (c *frontendController) Views() ([]View, string) {
	views, fallback := c.Controller.Views()
	return c.reconcile(views, fallback)
}

func (c *frontendController) reconcile(views []View, fallback string) ([]View, string) {
	if !c.initialized {
		c.active, c.initialized = fallback, true
	}
	for _, v := range views {
		if v.Open && v.ID == c.active {
			return views, c.active
		}
	}
	c.active = ""
	for _, v := range views {
		if v.Open {
			c.active = v.ID
			break
		}
	}
	return views, c.active
}

func (c *frontendController) Action(action, id string) {
	if action == "quit" {
		c.detached = true
	}
	if c.detached {
		return
	}
	c.Controller.Action(action, id)
	if action == "select" {
		c.active = id
	} else if action == "new" || action == "fork" {
		_, c.active = c.Controller.Views()
	}
}

type frontendFrame struct {
	kind byte
	data []byte
}

type frontendEvent struct {
	peer *frontend
	frontendFrame
}

type frontend struct {
	host       host
	controller frontendController
	out        chan frontendFrame
	end        chan []byte
	done       chan struct{}
	writes     []tabInput
	shared     *Shared
	drafts     map[string]*privateDraft
}

type tabInput struct {
	session *Session
	data    []byte
}

func (p *frontend) consume(flush bool) {
	p.host.views, p.host.active = p.controller.Views()
	p.host.consume(flush)
}

func (p *frontend) appendInput(session *Session, data []byte) {
	if p.controller.detached || p.privateInput(session, data) {
		return
	}
	if n := len(p.writes); n > 0 && p.writes[n-1].session == session {
		p.writes[n-1].data = append(p.writes[n-1].data, data...)
		return
	}
	p.writes = append(p.writes, tabInput{session, append([]byte(nil), data...)})
}

// Write queues screen updates in order. A blocked reader cannot hold up other
// terminals, and losing a diff invalidates this frontend's screen.
func (p *frontend) Write(data []byte) (int, error) {
	select {
	case p.out <- frontendFrame{framePaint, append([]byte(nil), data...)}:
		return len(data), nil
	default:
		return 0, io.ErrShortWrite
	}
}

func (s *Shared) serveFrontend(ctx context.Context, conn net.Conn, events chan<- frontendEvent) {
	_ = conn.SetReadDeadline(time.Now().Add(frontendTimeout))
	kind, data, err := readFrame(conn, 4+len(s.token))
	if err != nil || kind != frameAttach || len(data) != 4+len(s.token) || subtle.ConstantTimeCompare(data[4:], []byte(s.token)) != 1 {
		_ = conn.Close()
		return
	}
	if _, ok := decodeSize(data[:4]); !ok {
		_ = conn.Close()
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	peer := &frontend{out: make(chan frontendFrame, 16), end: make(chan []byte, 1), done: make(chan struct{})}
	post := func(frame frontendFrame) bool {
		select {
		case events <- frontendEvent{peer, frame}:
			return true
		case <-ctx.Done():
			return false
		}
	}
	if !post(frontendFrame{frameAttach, data[:4]}) {
		_ = conn.Close()
		return
	}
	go func() {
		defer close(peer.done)
		defer conn.Close()
		for {
			select {
			case message := <-peer.end:
				_ = writeFrame(conn, frameEnd, message)
				return
			case frame := <-peer.out:
				if writeFrame(conn, frame.kind, frame.data) != nil {
					return
				}
			}
		}
	}()
	for {
		kind, data, err := readFrame(conn, maxFrameInput)
		if err != nil || kind != frameInput && kind != frameResize {
			break
		}
		if !post(frontendFrame{kind, data}) {
			return
		}
	}
	post(frontendFrame{kind: frameEnd})
}

// Run starts serving authenticated frontends. An explicit quit from the last
// frontend stops the owner. On terminal loss, wait for reconnects before stopping.
func (s *Shared) Run(ctx context.Context, controller Controller) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer s.listener.Close()
	events := make(chan frontendEvent)
	acceptError := make(chan error, 1)
	s.StartupLog.Event("owner.frontends.serving")
	go func() {
		for {
			conn, err := s.listener.Accept()
			if err != nil {
				acceptError <- err
				return
			}
			go s.serveFrontend(ctx, conn, events)
		}
	}()

	inputs := make(map[*Session]*tabInputQueue)
	defer func() {
		for _, queue := range inputs {
			close(queue.data)
		}
	}()
	ticker := time.NewTicker(40 * time.Millisecond)
	defer ticker.Stop()
	idle := time.NewTimer(10 * time.Second)
	defer idle.Stop()
	flushInput := func(peer *frontend) bool {
		defer func() { peer.writes = nil }()
		for _, write := range peer.writes {
			queue := inputs[write.session]
			if queue == nil {
				queue = newTabInputQueue(write.session)
				inputs[write.session] = queue
			}
			if !queue.push(write.data) {
				s.detach(peer, []byte("tabs: terminal input queue is full"))
				return false
			}
		}
		return true
	}
	for {
		hadFrontends := s.FrontendCount() > 0
		select {
		case <-ctx.Done():
			s.StartupLog.Event("owner.stop.canceled")
			return nil
		case err := <-acceptError:
			s.StartupLog.Event("owner.stop.accept_failed")
			return err
		case <-idle.C:
			s.StartupLog.Event("owner.stop.idle_timeout")
			return nil
		case event := <-events:
			peer := event.peer
			if event.kind != frameAttach {
				if _, attached := s.peers[peer]; !attached {
					continue
				}
			}
			switch event.kind {
			case frameAttach:
				size, _ := decodeSize(event.data)
				peer.controller.Controller = controller
				peer.shared = s
				peer.drafts = make(map[string]*privateDraft)
				peer.host = host{controller: &peer.controller, writeInput: peer.appendInput, privateView: peer.privateView}
				s.peers[peer] = struct{}{}
				s.StartupLog.Number("owner.frontend.attached", "count", s.FrontendCount())
				s.resize(peer, size, controller)
				peer.out <- frontendFrame{kind: frameReady}
				if s.focused == nil {
					s.focused = peer
				}
				if v := peer.host.selected(); v != nil {
					peer.claim(v.Session)
				}
			case frameEnd:
				s.detach(peer, nil)
			case frameResize:
				if size, ok := decodeSize(event.data); ok {
					s.resize(peer, size, controller)
				}
			case frameInput:
				s.focused = peer
				peer.host.pending = append(peer.host.pending, event.data...)
				peer.host.pendingAt = time.Now()
				peer.consume(false)
				if flushInput(peer) && peer.controller.detached {
					if s.FrontendCount() == 1 {
						s.StartupLog.Event("owner.stop.last_frontend_quit")
						return nil
					}
					s.detach(peer, nil)
				}
			}
		case now := <-ticker.C:
			for peer := range s.peers {
				if len(peer.host.pending) > 0 && now.Sub(peer.host.pendingAt) >= 40*time.Millisecond {
					peer.consume(true)
					flushInput(peer)
				}
			}
			if controller.Tick() {
				s.StartupLog.Event("owner.stop.controller_quit")
				return nil
			}
			if s.FrontendCount() == 0 {
				break
			}
			views, active := controller.Views()
			if source, ok := controller.(FrontendController); ok {
				for _, action := range source.TakeActions() {
					for peer := range s.peers {
						if !peer.ownsTab(action.Source) {
							continue
						}
						if action.Action == "list" && peer.controller.active == action.Source {
							peer.host.views, peer.host.active = peer.controller.reconcile(views, active)
							peer.host.openList()
						} else if action.Target != "" && peer.controller.active == action.Source {
							peer.controller.active = action.Target
						}
					}
				}
			}
			live := make(map[*Session]struct{}, len(views))
			for _, v := range views {
				live[v.Session] = struct{}{}
			}
			for session := range s.native {
				if _, ok := live[session]; !ok {
					delete(s.native, session)
				}
			}
			for session, queue := range inputs {
				if _, ok := live[session]; !ok {
					close(queue.data)
					delete(inputs, session)
				}
			}
			if s.focused == nil {
				for peer := range s.peers {
					s.focused = peer
					break
				}
			}
			requested, ok := controller.(ListRequester)
			openList := ok && requested.TakeList()
			for peer := range s.peers {
				peer.host.views, peer.host.active = peer.controller.reconcile(views, active)
				peer.pollDrafts()
				peer.host.skipClipboard = peer != s.focused
				peer.host.allowClipboard = peer.ownsTab
				if openList && peer == s.focused {
					peer.host.openList()
				}
				if err := peer.host.draw(peer); err != nil {
					s.detach(peer, []byte("tabs: terminal is not keeping up with screen updates"))
				}
			}
		}
		hasFrontends := s.FrontendCount() > 0
		// Only membership transitions change the reconnect deadline, regardless
		// of whether the last frontend left during input or a screen tick.
		switch {
		case hasFrontends && !hadFrontends:
			idle.Stop()
		case !hasFrontends && hadFrontends:
			idle.Reset(5 * time.Second)
		}
		if hasFrontends {
			s.resizeChildren(controller)
		}
	}
}

func (s *Shared) detach(peer *frontend, message []byte) {
	if _, ok := s.peers[peer]; !ok {
		return
	}
	delete(s.peers, peer)
	for session, owner := range s.native {
		if owner == peer {
			// Do not expose a disconnected terminal's draft or approval state.
			s.native[session] = nil
		}
	}
	s.StartupLog.Number("owner.frontend.detached", "count", s.FrontendCount())
	if s.focused == peer {
		s.focused = nil
	}
	peer.end <- message
}

func (s *Shared) resize(peer *frontend, size frontendSize, controller Controller) {
	h := &peer.host
	if h.width == size.width && h.height == size.height {
		return
	}
	h.width, h.height, h.rows = size.width, size.height, nil
	h.views, h.active = peer.controller.Views()
	h.bar()
	h.clampListOffset()
}

// Use the smallest attached viewport, so the complete child screen and its
// coordinates are usable on every terminal, regardless of attachment order.
func (s *Shared) resizeChildren(controller Controller) {
	size := frontendSize{512, 256}
	for peer := range s.peers {
		size.width = min(size.width, peer.host.width)
		size.height = min(size.height, max(1, peer.host.height-1))
	}
	if size != s.size {
		s.size = size
		controller.Resize(size.width, size.height)
	}
	for peer := range s.peers {
		peer.host.contentWidth, peer.host.contentHeight = size.width, size.height
	}
}

type tabInputQueue struct {
	mu    sync.Mutex
	bytes int
	data  chan []byte
}

func newTabInputQueue(session *Session) *tabInputQueue {
	q := &tabInputQueue{data: make(chan []byte, 128)}
	go func() {
		for data := range q.data {
			err := session.WriteInput(data)
			q.mu.Lock()
			q.bytes -= len(data)
			q.mu.Unlock()
			if errors.Is(err, ErrExited) {
				return
			}
		}
	}()
	return q
}

func (q *tabInputQueue) push(data []byte) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.bytes+len(data) > maxSharedPaste+len(bracketedPasteStart)+len(bracketedPasteEnd)+maxFrameInput {
		return false
	}
	select {
	case q.data <- data:
		q.bytes += len(data)
		return true
	default:
		return false
	}
}
