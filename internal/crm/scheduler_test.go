package crm

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestSchedulerFencingRetriesAndAtomicFinish(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "crm.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	c := Config{Mode: "native"}
	now := time.Now().UTC()
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	task, e := saveTask(tx, c, Task{Title: "Follow up", State: "open", Owner: "robot"})
	if e != nil {
		t.Fatal(e)
	}
	deal, e := saveDeal(tx, Deal{Title: "Pilot", Stage: "lead", Currency: "USD"})
	if e != nil {
		t.Fatal(e)
	}
	input := ScheduleInput{Task: TaskRef{Provider: "native-tasks", ID: task.ID, Revision: task.Revision}, Due: now.Format(time.RFC3339Nano), Draft: Draft{DealID: deal.ID, Recipient: "robot@example.test", Body: "Synthetic"}, MaxAttempts: 2}
	job, e := scheduleJob(tx, c, "planner", input, now)
	if e != nil {
		t.Fatal(e)
	}
	first, e := claimJob(tx, c, "a", ClaimInput{1}, now)
	if e != nil || first.Job == nil {
		t.Fatal(first, e)
	}
	if _, e = finishJob(tx, c, "b", LeaseInput{job.ID, first.Job.LeaseToken}, now); !errors.Is(e, ErrLease) {
		t.Fatal("wrong owner", e)
	}
	second, e := claimJob(tx, c, "b", ClaimInput{1}, now.Add(2*time.Second))
	if e != nil || second.Job == nil || second.Job.Attempts != 2 || second.Job.LeaseToken == first.Job.LeaseToken {
		t.Fatal(second, e)
	}
	if _, e = finishJob(tx, c, "a", LeaseInput{job.ID, first.Job.LeaseToken}, now.Add(2*time.Second)); !errors.Is(e, ErrLease) {
		t.Fatal("stale lease", e)
	}
	last, e := retryJob(tx, "b", RetryInput{job.ID, second.Job.LeaseToken, "synthetic_failure"}, now.Add(2*time.Second))
	if e != nil || last.State != "failed" {
		t.Fatal(last, e)
	}
	none, e := claimJob(tx, c, "b", ClaimInput{1}, now.Add(10*time.Second))
	if e != nil || none.Job != nil {
		t.Fatal(none, e)
	}
	// New job: retry backoff must prevent immediate reacquisition.
	job, e = scheduleJob(tx, c, "planner", input, now)
	if e != nil {
		t.Fatal(e)
	}
	first, e = claimJob(tx, c, "a", ClaimInput{10}, now)
	if e != nil {
		t.Fatal(e)
	}
	retry, e := retryJob(tx, "a", RetryInput{job.ID, first.Job.LeaseToken, "transient"}, now)
	if e != nil || retry.State != "pending" {
		t.Fatal(retry, e)
	}
	none, e = claimJob(tx, c, "a", ClaimInput{10}, now.Add(500*time.Millisecond))
	if e != nil || none.Job != nil {
		t.Fatal("backoff ignored", none, e)
	}
	second, e = claimJob(tx, c, "a", ClaimInput{10}, now.Add(2*time.Second))
	if e != nil || second.Job == nil {
		t.Fatal(second, e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	// Fail after draft insertion. Both draft and successful job state must roll back.
	if _, e = s.DB.Exec(`CREATE TRIGGER fail_event BEFORE INSERT ON command_events BEGIN SELECT RAISE(ABORT,'injected'); END`); e != nil {
		t.Fatal(e)
	}
	cmd := Command{Key: "finish", Operation: "finish_job", Finish: &LeaseInput{job.ID, second.Job.LeaseToken}}
	if _, e = s.Execute("a", c, cmd); e == nil {
		t.Fatal("audit failure ignored")
	}
	drafts, _ := s.Drafts()
	if len(drafts) != 0 {
		t.Fatal("draft escaped rollback")
	}
	s.DB.Exec("DROP TRIGGER fail_event")
	result, e := s.Execute("a", c, cmd)
	if e != nil {
		t.Fatal(e)
	}
	var done Job
	json.Unmarshal(result.Value, &done)
	if done.State != "succeeded" || done.DraftID == "" {
		t.Fatal(done)
	}
	result, e = s.Execute("a", c, cmd)
	if e != nil || !result.Replayed {
		t.Fatal(result, e)
	}
	drafts, _ = s.Drafts()
	if len(drafts) != 1 {
		t.Fatal(drafts)
	}
	tasks, _ := s.Tasks(c)
	if len(tasks) != 1 || tasks[0].State != "open" {
		t.Fatal("draft completion changed task authority", tasks)
	}
}
func TestTaskChangesCancelJobsAndExpiryExhaustsBudget(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "crm.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	c := Config{Mode: "native"}
	now := time.Now().UTC()
	task, e := saveTask(tx, c, Task{Title: "Task", State: "open", Owner: "robot"})
	if e != nil {
		t.Fatal(e)
	}
	deal, e := saveDeal(tx, Deal{Title: "Deal", Stage: "lead", Currency: "USD"})
	if e != nil {
		t.Fatal(e)
	}
	input := ScheduleInput{Task: TaskRef{"native-tasks", task.ID, task.Revision}, Due: now.Format(time.RFC3339Nano), Draft: Draft{DealID: deal.ID, Recipient: "x", Body: "x"}, MaxAttempts: 1}
	job, e := scheduleJob(tx, c, "a", input, now)
	if e != nil {
		t.Fatal(e)
	}
	lease, e := claimJob(tx, c, "a", ClaimInput{10}, now)
	if e != nil || lease.Job == nil {
		t.Fatal(e)
	}
	task.State = "done"
	task, e = saveTask(tx, c, task)
	if e != nil {
		t.Fatal(e)
	}
	finished, e := finishJob(tx, c, "a", LeaseInput{job.ID, lease.Job.LeaseToken}, now)
	if e != nil || finished.State != "canceled" {
		t.Fatal(finished, e)
	}
	if _, e = scheduleJob(tx, c, "a", input, now); !errors.Is(e, ErrTaskChanged) {
		t.Fatal("stale task scheduled", e)
	}
	// Explicit owner reopen is allowed with a new revision; old jobs stay canceled.
	task.State = "open"
	task, e = saveTask(tx, c, task)
	if e != nil {
		t.Fatal(e)
	}
	input.Task.Revision = task.Revision
	job, e = scheduleJob(tx, c, "a", input, now)
	if e != nil {
		t.Fatal(e)
	}
	lease, e = claimJob(tx, c, "a", ClaimInput{1}, now)
	if e != nil || lease.Job == nil {
		t.Fatal(e)
	}
	none, e := claimJob(tx, c, "b", ClaimInput{1}, now.Add(2*time.Second))
	if e != nil || none.Job != nil {
		t.Fatal(none, e)
	}
	exhausted, e := loadJob(tx, job.ID)
	if e != nil || exhausted.State != "failed" {
		t.Fatal(exhausted, e)
	}
}
