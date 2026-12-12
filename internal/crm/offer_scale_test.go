package crm

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Ten deals per block: A then B, A alone, another product, six open.
func TestOfferScale(t *testing.T) {
	if os.Getenv("CRM_SCALE") != "1" {
		t.Skip("opt-in scale run")
	}
	for _, n := range []int{10000, 100000, 1000000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			s, err := Open(filepath.Join(t.TempDir(), "scale.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer s.DB.Close()
			_, err = s.DB.Exec(`WITH RECURSIVE seq(x) AS (VALUES(0) UNION ALL SELECT x+1 FROM seq WHERE x+1<?)
 INSERT INTO deals(id,payload,version) SELECT 'd'||x,json_object('id','d'||x,'entity_id','e'||(CASE WHEN x%10=1 THEN x-1 ELSE x END),'stage',CASE WHEN x%10<4 THEN 'won' ELSE 'lead' END,'products',json_array(CASE x%10 WHEN 1 THEN 'workshop' WHEN 3 THEN 'advisory' ELSE 'keynote' END)),1 FROM seq`, n)
			if err != nil {
				t.Fatal(err)
			}
			_, err = s.DB.Exec(`INSERT INTO stage_history(deal_id,pipeline,from_stage,to_stage,category,at) SELECT id,'default','lead','won','won',CASE WHEN rowid%10=2 THEN '2025-02-01T00:00:00Z' ELSE '2025-01-01T00:00:00Z' END FROM deals WHERE rowid%10 BETWEEN 1 AND 4`)
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			r, err := s.Offers(catalogConfig(), nil, "e2", 5)
			elapsed := time.Since(start)
			if err != nil || r.Customers != 3*n/10 || len(r.Offers) != 1 || r.Offers[0].SupportingCustomers != n/10 || r.Offers[0].EligibleCustomers != n/5 {
				t.Fatal(err, r)
			}
			t.Logf("rows=%d ordered_offers_ms=%.2f", n, float64(elapsed)/1e6)
		})
	}
}
