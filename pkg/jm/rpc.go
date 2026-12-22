package jm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
)

// The remote API is newline-delimited JSON over a pipe: `jm api` reads
// calls on stdin and writes results on stdout. Over ssh this gives the GUI
// the same Service on a remote host as on this machine.

type rpcRequest struct {
	ID     int64           `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// ServeRPC answers calls from r on w until r ends or ctx is done. Calls run
// concurrently; each answer is one line.
func ServeRPC(ctx context.Context, svc *Service, r io.Reader, w io.Writer) error {
	var wmu sync.Mutex
	var wg sync.WaitGroup
	defer wg.Wait()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			continue
		}
		wg.Add(1)
		go func(req rpcRequest) {
			defer wg.Done()
			resp := rpcResponse{ID: req.ID}
			res, err := svc.Call(ctx, req.Method, req.Params)
			if err != nil {
				resp.Error = err.Error()
			} else {
				resp.Result = res
			}
			b, _ := json.Marshal(resp)
			wmu.Lock()
			w.Write(append(b, '\n'))
			wmu.Unlock()
		}(req)
		if ctx.Err() != nil {
			break
		}
	}
	return sc.Err()
}

// RPCClient calls a ServeRPC peer.
type RPCClient struct {
	w       io.Writer
	mu      sync.Mutex
	next    int64
	pending map[int64]chan rpcResponse
	done    chan struct{}
	err     error
}

// NewRPCClient reads answers from r and sends calls to w.
func NewRPCClient(r io.Reader, w io.Writer) *RPCClient {
	c := &RPCClient{w: w, pending: map[int64]chan rpcResponse{}, done: make(chan struct{})}
	go c.read(r)
	return c
}

func (c *RPCClient) read(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	for sc.Scan() {
		var resp rpcResponse
		if err := json.Unmarshal(sc.Bytes(), &resp); err != nil {
			continue
		}
		c.mu.Lock()
		ch := c.pending[resp.ID]
		delete(c.pending, resp.ID)
		c.mu.Unlock()
		if ch != nil {
			ch <- resp
		}
	}
	c.mu.Lock()
	c.err = sc.Err()
	if c.err == nil {
		c.err = io.EOF
	}
	c.mu.Unlock()
	close(c.done)
}

// Call sends one call and waits for its answer. Result may be a pointer to
// decode into, or *json.RawMessage.
func (c *RPCClient) Call(ctx context.Context, method string, params, result any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	c.mu.Lock()
	if c.err != nil {
		err := c.err
		c.mu.Unlock()
		return fmt.Errorf("connection closed: %w", err)
	}
	c.next++
	id := c.next
	ch := make(chan rpcResponse, 1)
	c.pending[id] = ch
	b, _ := json.Marshal(rpcRequest{ID: id, Method: method, Params: raw})
	_, err = c.w.Write(append(b, '\n'))
	c.mu.Unlock()
	if err != nil {
		return err
	}
	select {
	case resp := <-ch:
		if resp.Error != "" {
			return errors.New(resp.Error)
		}
		if result == nil {
			return nil
		}
		if rm, ok := result.(*json.RawMessage); ok {
			*rm = resp.Result
			return nil
		}
		return json.Unmarshal(resp.Result, result)
	case <-c.done:
		c.mu.Lock()
		defer c.mu.Unlock()
		return fmt.Errorf("connection closed: %w", c.err)
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return ctx.Err()
	}
}

// Done is closed when the connection ends.
func (c *RPCClient) Done() <-chan struct{} { return c.done }

// RemoteHost is a live `jm api` session on a host over ssh.
type RemoteHost struct {
	*RPCClient
	Host   *Host
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stderr *lockedWriter
}

// Connect starts `jm api` on the host and checks it answers.
func Connect(ctx context.Context, h *Host) (*RemoteHost, error) {
	argv := h.SSHCommand([]string{"api"}, false)
	cmd := exec.Command(argv[0], argv[1:]...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr := &lockedWriter{w: &bytes.Buffer{}}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	rh := &RemoteHost{RPCClient: NewRPCClient(stdout, stdin), Host: h, cmd: cmd, stdin: stdin, stderr: stderr}
	go cmd.Wait()
	var v string
	if err := rh.Call(ctx, "Version", Empty{}, &v); err != nil {
		rh.Close()
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			msg += " (" + err.Error() + ")"
		}
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("%s: %s", h.Name, msg)
	}
	return rh, nil
}

// Close ends the ssh session (and with it the remote jm api).
func (r *RemoteHost) Close() {
	r.stdin.Close()
	if r.cmd.Process != nil {
		r.cmd.Process.Kill()
	}
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.(*bytes.Buffer).String()
}

// Stderr is what ssh and the remote jm printed on stderr so far.
func (r *RemoteHost) Stderr() string { return r.stderr.String() }

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
