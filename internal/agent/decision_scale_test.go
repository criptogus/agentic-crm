package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"testing"
	"time"
)

// Run explicitly with CRM_SCALE=1. Each opportunity has one decision.
func TestDecisionScale(t *testing.T) {
	if os.Getenv("CRM_SCALE") != "1" {
		t.Skip("opt-in scale run")
	}
	for _, n := range []int{10000, 100000, 1000000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			s := setup(t)
			s.Principal = &Principal{ID: "sales", Visibility: "own", Scopes: map[string]string{"learning:read": "allow", "learning:write": "allow", "opportunities:read": "allow"}}
			db := s.Store.DB
			_, err := db.Exec(`WITH RECURSIVE seq(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM seq WHERE x<?)
 INSERT INTO deals(id,payload,version) SELECT 'd'||x,json_object('id','d'||x,'owner','sales','stage','lead','title','Synthetic'),1 FROM seq`, n)
			if err != nil {
				t.Fatal(err)
			}
			_, err = db.Exec(`INSERT INTO sales_decisions(id,opportunity_id,action,product,actor,at,stage) SELECT 'choice-'||id,id,'wait','','sales','2026-01-01T00:00:00Z','lead' FROM deals`)
			if err != nil {
				t.Fatal(err)
			}
			var count int
			if err = db.QueryRow("SELECT count(*) FROM sales_decisions").Scan(&count); err != nil || count != n {
				t.Fatal(count, err)
			}
			for _, op := range []string{"decisions", "record_decision"} {
				var samples []time.Duration
				for i := 0; i < 31; i++ {
					id := 1 + (i*7919)%n
					raw := fmt.Sprintf(`{"op":"decisions","opportunity_id":"d%d"}`, id)
					if op == "record_decision" {
						raw = fmt.Sprintf(`{"op":"record_decision","key":"k%d","sales_decision":{"opportunity_id":"d%d","decision_id":"choice-d%d","outcome":"accepted"}}`, i, id, id)
					}
					start := time.Now()
					r := s.Call("crm_learning", []byte(raw))
					elapsed := time.Since(start)
					if !r.OK {
						t.Fatal(r.Error)
					}
					if op == "decisions" {
						var v struct{ Items []struct{ ID string } }
						b, err := json.Marshal(r.Data)
						if err != nil || json.Unmarshal(b, &v) != nil || len(v.Items) != 1 || v.Items[0].ID != fmt.Sprintf("choice-d%d", id) {
							t.Fatal("incorrect read", string(b))
						}
					}
					if i > 0 {
						samples = append(samples, elapsed)
					}
				}
				sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
				t.Logf("rows=%d op=%s samples=30 p50_us=%d p95_us=%d", n, op, samples[14].Microseconds(), samples[28].Microseconds())
			}
			if err = db.QueryRow("SELECT count(*) FROM sales_results").Scan(&count); err != nil || count != 31 {
				t.Fatal(count, err)
			}
		})
	}
}
