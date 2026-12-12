package crm

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var projectionKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

type projectedEntity struct {
	ID              string  `json:"id"`
	Kind            string  `json:"kind"`
	Name            string  `json:"name"`
	Revision        int64   `json:"revision"`
	Deleted         *bool   `json:"deleted"`
	Status          *string `json:"status"`
	Confidentiality *string `json:"confidentiality"`
}

func readProjection(root *os.Root, c Config, out *Scan) error {
	invalid := errors.New("invalid or stale read-only entity projection")
	const file = "entities.json"
	const limit = 16 << 20
	info, err := root.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return invalid
	}
	f, err := root.Open(file)
	if err != nil {
		return invalid
	}
	defer f.Close()
	var snapshot struct {
		Version   int               `json:"version"`
		Namespace string            `json:"namespace"`
		Generated time.Time         `json:"generated_at"`
		Cursor    int64             `json:"cursor"`
		Entities  []projectedEntity `json:"entities"`
	}
	reader := &io.LimitedReader{R: f, N: limit + 1}
	dec := json.NewDecoder(reader)
	dec.DisallowUnknownFields()
	if dec.Decode(&snapshot) != nil || dec.Decode(new(any)) != io.EOF || reader.N == 0 {
		return invalid
	}
	age := time.Since(snapshot.Generated)
	if snapshot.Version != 1 || snapshot.Namespace != c.Namespace || age < 0 || age > 5*time.Minute || len(snapshot.Entities) == 0 || len(snapshot.Entities) > 10000 {
		return invalid
	}
	seen := map[string]bool{}
	revisions := map[int64]bool{}
	for _, row := range snapshot.Entities {
		if !projectionKey.MatchString(row.ID) || seen[row.ID] || row.Revision < 1 || row.Revision > snapshot.Cursor || revisions[row.Revision] || row.Deleted == nil || row.Status == nil || row.Confidentiality == nil || (row.Kind != "person" && row.Kind != "organization") {
			return invalid
		}
		seen[row.ID] = true
		revisions[row.Revision] = true
		if *row.Deleted || c.Access.hidden(*row.Status) || c.Access.blocked(*row.Confidentiality) {
			continue
		}
		if strings.TrimSpace(row.Name) == "" || len(row.Name) > 512 {
			return invalid
		}
		meta := map[string]any{"status": *row.Status, "confidentiality": *row.Confidentiality}
		out.Entities = append(out.Entities, Entity{ID: c.Namespace + ":" + row.ID, Name: row.Name, Kind: row.Kind, Source: file, Revision: strconv.FormatInt(row.Revision, 10), Metadata: meta})
		out.IdentitySources["id_field"]++
	}
	if !revisions[snapshot.Cursor] {
		return invalid
	}
	return nil
}
