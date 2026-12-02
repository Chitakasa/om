package localui

import (
	"context"
	"net/http"
)

// Machine is one of the user's other machines (OM_MACHINES): a name the page uses and the ssh host it stands for.
type Machine struct {
	Name string `json:"name"`
	Host string `json:"host"`
}

// machines is GET /api/machines: the configured machines, and the address of each one already opened.
func (s *Server) machines(w http.ResponseWriter, r *http.Request) {
	s.tmu.Lock()
	defer s.tmu.Unlock()
	out := []map[string]string{}
	for _, m := range s.Machines {
		out = append(out, map[string]string{"name": m.Name, "host": m.Host, "url": s.tunnels[m.Name]})
	}
	writeJSON(w, out)
}

// openMachine is POST /api/machine {name}: that machine's panel through SSH (Tunnel), opened once per session and
// kept until this one ends. Only a configured machine can be named: the page never gives a host.
func (s *Server) openMachine(w http.ResponseWriter, r *http.Request) {
	var req struct{ Name string }
	if !decodeJSON(w, r, maxBody, &req) {
		return
	}
	var m *Machine
	for i := range s.Machines {
		if s.Machines[i].Name == req.Name {
			m = &s.Machines[i]
		}
	}
	if m == nil || s.Tunnel == nil {
		http.Error(w, "no such machine (OM_MACHINES lists them)", http.StatusNotFound)
		return
	}
	s.tmu.Lock()
	url := s.tunnels[m.Name]
	s.tmu.Unlock()
	if url == "" {
		if !s.opening.TryLock() {
			http.Error(w, "another machine is being opened", http.StatusConflict)
			return
		}
		defer s.opening.Unlock()
		base := s.base
		if base == nil {
			base = context.Background()
		}
		var err error
		if url, err = s.Tunnel(base, *m); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		s.tmu.Lock()
		s.tunnels[m.Name] = url
		s.tmu.Unlock()
	}
	writeJSON(w, map[string]string{"url": url})
}
