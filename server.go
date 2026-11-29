package mcptool

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/nlink-jp/mcp"
	"github.com/nlink-jp/mcp/server"
)

// Info names the server (design §2.1).
type Info struct {
	Name, Version string
	Instructions  string // omitted when empty
}

// Options are the server's options; the zero value is the organization's
// defaults (design §2.1).
type Options struct {
	Workers       int           // default 1
	QueueDepth    int           // default 256
	ShutdownGrace time.Duration // default 5s; at least a cleanup's own bound where it has one
	Logger        *slog.Logger  // nil: Warn and above to stderr
	LogCalls      bool          // per call, Debug with the tool's name, the time and the result's size
}

const defaultQueueDepth = 256

// Server is an MCP tool server: nlink-jp/mcp's ToolServer with the tool
// conventions on top.
type Server struct {
	ts       *server.ToolServer
	log      *slog.Logger
	logCalls bool

	mu    sync.Mutex
	tools []Tool
}

// Tool is one tool's definition. InputSchema is written by hand.
// Annotations, when set, is a JSON object handed to nlink-jp/mcp as it is
// and sent as the tool's annotations in tools/list (readOnlyHint and the
// rest), its content and key order as registered and its whitespace
// compacted; its content is not checked (design §2.2 item 6).
type Tool struct {
	Name, Description string
	InputSchema       json.RawMessage
	Annotations       json.RawMessage
}

// New returns a server answering as info.
func New(info Info, opts Options) (*Server, error) {
	log := opts.Logger
	if log == nil {
		log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	}
	if opts.QueueDepth == 0 {
		opts.QueueDepth = defaultQueueDepth
	}
	ts, err := server.New(server.Info{
		Server:       mcp.Implementation{Name: info.Name, Version: info.Version},
		Instructions: info.Instructions,
	}, server.Options{
		Workers:       opts.Workers,
		QueueDepth:    opts.QueueDepth,
		ShutdownGrace: opts.ShutdownGrace,
		Logger:        log,
	})
	if err != nil {
		return nil, err
	}
	return &Server{ts: ts, log: log, logCalls: opts.LogCalls}, nil
}

// Serve answers over in and out until in ends, ctx is cancelled or a write
// fails (nlink-jp/mcp's ToolServer.Serve). A server is served once.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	return s.ts.Serve(ctx, in, out)
}

// Tools returns the registered tools in registration order.
func (s *Server) Tools() []Tool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Tool(nil), s.tools...)
}

type requestKey struct{}

// Meta returns the call's _meta, or nil (design §2.6).
func Meta(ctx context.Context) map[string]json.RawMessage {
	if req, ok := ctx.Value(requestKey{}).(*server.Request); ok {
		return req.Meta
	}
	return nil
}

// register adds the tool to the protocol server with a handler that runs h
// and turns its answer into a result.
func (s *Server) register(t Tool, h func(ctx context.Context, args json.RawMessage) (any, error)) error {
	err := s.ts.AddTool(server.Tool{Name: t.Name, Description: t.Description, InputSchema: t.InputSchema, Annotations: t.Annotations},
		func(ctx context.Context, req *server.Request) (*server.Result, error) {
			ctx = context.WithValue(ctx, requestKey{}, req)
			start := time.Now()
			res := toResult(h(ctx, req.Arguments))
			if s.logCalls {
				n := 0
				for _, b := range res.Content {
					n += len(b)
				}
				s.log.Debug("mcptool: call", "tool", req.Name, "took", time.Since(start), "bytes", n, "is_error", res.IsError)
			}
			return res, nil
		})
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.tools = append(s.tools, t)
	s.mu.Unlock()
	return nil
}
