package crm

import "errors"

// SaveLinked validates external references identically across every transport.
func SaveLinked(s *Store, c Config, d Deal) (Deal, error) {
	if e := ValidateLink(c, d); e != nil {
		return d, e
	}
	if e := c.priceLineItems(&d); e != nil {
		return d, e
	}
	if e := c.checkProducts(d.Products); e != nil {
		return d, e
	}
	return s.SaveWith(c.Effective(), d)
}

func ValidateLink(c Config, d Deal) error {
	contacts, err := normalizeContacts(d.ContactIDs)
	if err != nil {
		return err
	}
	if d.EntityID == "" && len(contacts) == 0 {
		return nil
	}
	scan, e := ScanBrain(c)
	if e != nil {
		return e
	}
	known := make(map[string]string, len(scan.Entities))
	for _, x := range scan.Entities {
		if x.Kind == "person" || x.Kind == "organization" {
			known[x.ID] = x.Kind
		}
	}
	if d.EntityID != "" && known[d.EntityID] == "" {
		return errors.New("entity reference unavailable")
	}
	for _, cid := range contacts {
		if known[cid] == "" {
			return errors.New("contact entity reference unavailable: " + cid)
		}
	}
	return nil
}
