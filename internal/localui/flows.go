package localui

import (
	"net/http"
	"strings"

	"github.com/Chitakasa/om/internal/flow"
)

// The CLI's question flows (internal/flow): the page draws them from /api/flows, so every question, choice and check
// comes from the CLI and the page has none of its own. Checks and suggestions run the CLI's own functions; the answers
// become a run request (/api/flow/args) that /api/run checks against the command table like any other.

const maxAnswers = 64

type flowRequest struct {
	Flow      string       `json:"flow"`
	Workspace string       `json:"workspace"`
	Check     string       `json:"check"`
	Source    string       `json:"source"`
	Value     string       `json:"value"`
	Answers   flow.Answers `json:"answers"`
}

func (s *Server) flowOf(key string) (flow.Flow, bool) {
	for _, f := range s.Flows {
		if f.Key == key {
			return f, true
		}
	}
	return flow.Flow{}, false
}

// readFlow reads a flow request and checks its size: answers are text the CLI's checks read, never run.
func (s *Server) readFlow(w http.ResponseWriter, r *http.Request) (flowRequest, flow.Flow, bool) {
	var req flowRequest
	if !decodeJSON(w, r, maxBody, &req) {
		return req, flow.Flow{}, false
	}
	f, ok := s.flowOf(req.Flow)
	if !ok {
		http.Error(w, "unknown flow", http.StatusNotFound)
		return req, f, false
	}
	if len(req.Answers) > maxAnswers || len(req.Value) > maxText {
		http.Error(w, "too many or too long answers", http.StatusBadRequest)
		return req, f, false
	}
	for k, v := range req.Answers {
		if len(k) > 64 || len(v) > maxItems*maxText {
			http.Error(w, "too long an answer", http.StatusBadRequest)
			return req, f, false
		}
	}
	if req.Answers == nil {
		req.Answers = flow.Answers{}
	}
	return req, f, true
}

func (s *Server) flowRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/flows", s.api(func(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.Flows) }))
	// check: a step's named check on one answer, in the workspace's folder (a name already taken there).
	mux.HandleFunc("POST /api/flow/check", s.api(func(w http.ResponseWriter, r *http.Request) {
		req, _, ok := s.readFlow(w, r)
		if !ok {
			return
		}
		msg := ""
		if s.FlowCheck != nil {
			msg = s.FlowCheck(s.workspaceDir(r, req.Workspace), req.Check, req.Value, req.Answers)
		}
		writeJSON(w, map[string]string{"message": msg})
	}))
	// suggest: what an image says about itself; it may download the image, so it is one change at a time.
	mux.HandleFunc("POST /api/flow/suggest", s.api(func(w http.ResponseWriter, r *http.Request) {
		req, _, ok := s.readFlow(w, r)
		if !ok {
			return
		}
		if s.FlowSuggest == nil {
			writeJSON(w, map[string]string{})
			return
		}
		if !s.busy.TryLock() {
			http.Error(w, "another action is still running", http.StatusConflict)
			return
		}
		defer s.busy.Unlock()
		found, err := s.FlowSuggest(req.Source, strings.TrimSpace(req.Value))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, found)
	}))
	// args: the answers as the command's run request, with the summary in words and the command line so far.
	mux.HandleFunc("POST /api/flow/args", s.api(func(w http.ResponseWriter, r *http.Request) {
		req, f, ok := s.readFlow(w, r)
		if !ok {
			return
		}
		args := f.Args(req.Answers)
		writeJSON(w, map[string]any{"op": f.Command, "args": args, "summary": f.Summary(req.Answers), "command": s.lineOf(f.Command, args)})
	}))
}

// lineOf is the command line of a run request as typed, without checking it (the run checks it): for showing how far
// the answers have got.
func (s *Server) lineOf(key string, args map[string]any) string {
	op, ok := s.ops[key]
	if !ok {
		return ""
	}
	argv := append([]string{"om"}, op.Words...)
	for _, p := range op.Params {
		var vals []string
		switch v := args[p.Name].(type) {
		case bool:
			if v {
				argv = append(argv, p.Flag)
			}
			continue
		case string:
			vals = []string{v}
		case []any:
			for _, e := range v {
				if t, ok := e.(string); ok {
					vals = append(vals, t)
				}
			}
		}
		for _, v := range vals {
			if p.Flag != "" {
				argv = append(argv, p.Flag)
			}
			argv = append(argv, v)
		}
	}
	return Quote(argv)
}
