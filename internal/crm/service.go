package crm

import "errors"

// SaveLinked validates external references identically across every transport.
func SaveLinked(s *Store, c Config, d Deal) (Deal, error) {
	if d.EntityID != "" {
		scan, e := ScanBrain(c)
		if e != nil {
			return d, e
		}
		found := false
		for _, x := range scan.Entities {
			if x.ID == d.EntityID {
				found = true
				break
			}
		}
		if !found {
			return d, errors.New("entity reference unavailable")
		}
	}
	return s.Save(d)
}
