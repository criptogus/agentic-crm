package crm

import (
	"testing"
	"time"
)

func observationFixture(t *testing.T) (*Store, Config, ObservationInput) {
	t.Helper()
	s, _, _ := ftStore(t)
	c, id := relationshipFixture(t)
	now := time.Now().UTC()
	src, err := exec[Source](t, s, "sales", c, Command{Key: "preference-source", Operation: "record_source", Source: &SourceInput{Kind: "email", ExternalRef: "synthetic-preference", EntityIDs: []string{id}, OccurredAt: now.Add(-time.Hour).Format(time.RFC3339), Text: "Please contact me by message and send a one-page agenda."}})
	if err != nil {
		t.Fatal(err)
	}
	return s, c, ObservationInput{SubjectID: id, Kind: "channel_preference", Value: "message", Basis: "declared", Confidence: .95, ObservedAt: src.OccurredAt, ExpiresAt: now.Add(30 * 24 * time.Hour).Format(time.RFC3339), Status: "active", Evidence: []Evidence{{Kind: "source", ID: src.ID, Revision: src.Revision, Quote: "Please contact me by message"}}}
}
func writeObservation(t *testing.T, s *Store, c Config, in ObservationInput, key string) RelationshipObservation {
	t.Helper()
	out, err := exec[RelationshipObservation](t, s, "sales", c, Command{Key: key, Operation: "record_observation", Observation: &in})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func TestRelationshipDeclaredPreferenceConflictCorrectionAndExpiry(t *testing.T) {
	s, c, in := observationFixture(t)
	now := time.Now().UTC()
	original := writeObservation(t, s, c, in, "first")
	same := writeObservation(t, s, c, in, "same-fact")
	if same.ID != original.ID {
		t.Fatal("duplicate observation")
	}
	brief, err := s.RelationshipBrief(in.SubjectID, 90, now, nil)
	if err != nil || brief.PreferredChannel == nil || *brief.PreferredChannel != "message" || brief.ByChannel["email"] != 1 {
		t.Fatal(brief, err)
	}
	conflict := in
	conflict.Value = "email"
	// This assertion deliberately conflicts with the first. The core checks quote
	// provenance, not interpretation; it must expose the contradiction, not choose.
	other := writeObservation(t, s, c, conflict, "conflict")
	brief, err = s.RelationshipBrief(in.SubjectID, 90, now, nil)
	if err != nil || brief.PreferredChannel != nil || len(brief.Conflicts) != 1 {
		t.Fatal(brief, err)
	}
	retract := conflict
	retract.Supersedes = other.ID
	retract.Status = "retracted"
	writeObservation(t, s, c, retract, "retraction")
	brief, err = s.RelationshipBrief(in.SubjectID, 90, now, nil)
	if err != nil || brief.PreferredChannel == nil || *brief.PreferredChannel != "message" || len(brief.Conflicts) != 0 {
		t.Fatal(brief, err)
	}
	brief, err = s.RelationshipBrief(in.SubjectID, 90, now.Add(31*24*time.Hour), nil)
	if err != nil || brief.PreferredChannel != nil {
		t.Fatal(brief, err)
	}
	for _, o := range brief.Observations {
		if o.EffectiveStatus == "active" {
			t.Fatal(o)
		}
	}
}
func TestRelationshipObservationVisibilityRevisionsAndErasure(t *testing.T) {
	s, c, in := observationFixture(t)
	original := writeObservation(t, s, c, in, "first")
	brief, err := s.RelationshipBrief(in.SubjectID, 90, time.Now(), func(Source) bool { return false })
	if err != nil || len(brief.Observations) != 0 || brief.PreferredChannel != nil || len(brief.Conflicts) != 0 {
		t.Fatal(brief, err)
	}
	if _, err = s.ExecuteVisible("sales", c, Command{Key: "first", Operation: "record_observation", Observation: &in}, false, nil, func(Source) bool { return false }); err == nil {
		t.Fatal("hidden replay")
	}
	src, _ := s.Source(in.Evidence[0].ID)
	updated, err := exec[Source](t, s, "sales", c, Command{Key: "updated-proof", Operation: "record_source", Source: &SourceInput{Kind: src.Kind, ExternalRef: src.ExternalRef, EntityIDs: src.EntityIDs, OccurredAt: src.OccurredAt, Text: "Please contact me by email now."}})
	if err != nil {
		t.Fatal(err)
	}
	brief, err = s.RelationshipBrief(in.SubjectID, 90, time.Now(), nil)
	if err != nil || len(brief.Observations) != 0 {
		t.Fatal(brief, err)
	}
	correction := in
	correction.Supersedes = original.ID
	correction.Value = "email"
	correction.Evidence = []Evidence{{Kind: "source", ID: updated.ID, Revision: updated.Revision, Quote: "Please contact me by email now."}}
	writeObservation(t, s, c, correction, "correction")
	brief, err = s.RelationshipBrief(in.SubjectID, 90, time.Now(), nil)
	if err != nil || len(brief.Observations) != 2 || brief.PreferredChannel == nil || *brief.PreferredChannel != "email" {
		t.Fatal(brief, err)
	}
	report, err := SubjectExport(s, c, SubjectSelector{EntityID: in.SubjectID})
	if err != nil || len(report.RelatedRecords["relationship_observations"]) != 2 {
		t.Fatal(report, err)
	}
	if _, err = SubjectErase(s, c, SubjectSelector{EntityID: in.SubjectID}); err != nil {
		t.Fatal(err)
	}
	var n int
	s.DB.QueryRow("SELECT COUNT(*) FROM relationship_observations").Scan(&n)
	if n != 0 {
		t.Fatal("observations survived erasure")
	}
}
func TestRelationshipObservationRejectsUnsupportedClaims(t *testing.T) {
	s, c, in := observationFixture(t)
	for _, kind := range []string{"personality", "health", "political_affiliation", "vulnerability"} {
		bad := in
		bad.Kind = kind
		if _, err := s.Execute("sales", c, Command{Key: kind, Operation: "record_observation", Observation: &bad}); err == nil {
			t.Fatal(kind)
		}
	}
	in.Basis = "inferred"
	in.Model = ""
	if _, err := s.Execute("sales", c, Command{Key: "no-model", Operation: "record_observation", Observation: &in}); err == nil {
		t.Fatal("missing inference model accepted")
	}
	in.Model = "synthetic-model-v1"
	writeObservation(t, s, c, in, "inferred")
	brief, err := s.RelationshipBrief(in.SubjectID, 90, time.Now(), nil)
	if err != nil || brief.PreferredChannel != nil {
		t.Fatal("inference became preference", brief, err)
	}
}

func TestRelationshipObservationSurvivesExplicitIdentityMerge(t *testing.T) {
	s, c, in := observationFixture(t)
	original := writeObservation(t, s, c, in, "original")
	survivor, err := SaveEntity(c, SaveEntityInput{Kind: "person", Name: "Synthetic survivor"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Execute("manager", c, Command{Key: "merge", Operation: "merge_entities", Merge: &MergeInput{SurvivorID: survivor.ID, DuplicateID: in.SubjectID, Reason: "Synthetic duplicate"}}); err != nil {
		t.Fatal(err)
	}
	brief, err := s.RelationshipBrief(survivor.ID, 90, time.Now(), nil)
	if err != nil || len(brief.Observations) != 1 || brief.Observations[0].Input.SubjectID != in.SubjectID || brief.PreferredChannel == nil {
		t.Fatal(brief, err)
	}
	correction := in
	correction.SubjectID = survivor.ID
	correction.Supersedes = original.ID
	correction.Status = "disputed"
	writeObservation(t, s, c, correction, "merged-correction")
	brief, err = s.RelationshipBrief(survivor.ID, 90, time.Now(), nil)
	if err != nil || len(brief.Observations) != 2 || brief.PreferredChannel != nil {
		t.Fatal(brief, err)
	}
}

func TestRelationshipSchema17Migration(t *testing.T) {
	s, c, in := observationFixture(t)
	if _, err := s.DB.Exec("DROP TABLE relationship_observations; PRAGMA user_version=17"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(s.DB); err != nil {
		t.Fatal(err)
	}
	writeObservation(t, s, c, in, "migrated")
}

func TestDeclaredChannelSurvivesShortInteractionWindow(t *testing.T) {
	s, c, in := observationFixture(t)
	declaration := writeObservation(t, s, c, in, "declared")
	now := time.Now().UTC().Add(48 * time.Hour)
	read := func(at time.Time) RelationshipReport {
		b, err := s.RelationshipBrief(in.SubjectID, 1, at, nil)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := read(now)
	r := b.ChannelResolution
	if b.ObservedSources != 0 || len(b.Observations) != 1 || r.State != "declared" || len(r.DeclarationIDs) != 1 || r.DeclarationIDs[0] != declaration.ID || r.RecheckAt != in.ExpiresAt {
		t.Fatal(b)
	}
	alt := in
	alt.Value = "email"
	alt.ExpiresAt = now.Add(time.Hour).Format(time.RFC3339)
	writeObservation(t, s, c, alt, "alternate")
	b = read(now)
	if b.PreferredChannel != nil || b.ChannelResolution.State != "conflicting_declarations" || b.ChannelResolution.RecheckAt != alt.ExpiresAt {
		t.Fatal(b)
	}
	b = read(priorTime(alt.ExpiresAt))
	if b.PreferredChannel == nil || *b.PreferredChannel != "message" || b.ChannelResolution.State != "declared" {
		t.Fatal(b)
	}
	b = read(priorTime(in.ExpiresAt))
	if b.PreferredChannel != nil || b.ChannelResolution.State != "unknown" || len(b.ChannelResolution.DeclarationIDs) != 0 {
		t.Fatal(b)
	}
	hidden, err := s.RelationshipBrief(in.SubjectID, 1, now, func(Source) bool { return false })
	if err != nil || hidden.ChannelResolution.State != "unknown" || len(hidden.Observations) != 0 {
		t.Fatal(hidden, err)
	}
}
