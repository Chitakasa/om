package registry

import "strings"

// RenameSlots moves a workspace's port slots and stream ports to a new id, so its port numbers stay the same.
func (r Registry) RenameSlots(from, to string) error {
	for _, path := range []string{r.D.ServicePorts, r.D.StreamPorts, r.D.UDPPorts} {
		if err := renameKeys(path, from, to); err != nil {
			return err
		}
	}
	return nil
}

func renameKeys(path, from, to string) error {
	unlock, err := lockFor(path)
	if err != nil {
		return err
	}
	defer unlock()
	data := readObject(path)
	out, moved := map[string]any{}, false
	for k, v := range data {
		if svc, ok := strings.CutPrefix(k, from+"/"); ok {
			k, moved = to+"/"+svc, true
		}
		out[k] = v
	}
	if !moved {
		return nil
	}
	return writeJSON(path, out)
}
