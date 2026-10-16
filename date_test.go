package justworks

import (
	"encoding/json"
	"testing"
	"time"
)

func TestCalendarDate(t *testing.T) {
	var d Date
	if e := json.Unmarshal([]byte(`"2028-02-29"`), &d); e != nil {
		t.Fatal(e)
	}
	if d.AddDate(0, 0, 1).Day() != 1 {
		t.Fatal("native arithmetic")
	}
	for _, raw := range []string{`"2026-02-29"`, `"2026-11-01T00:00:00Z"`, `null`, `1`} {
		if e := json.Unmarshal([]byte(raw), &d); e == nil {
			t.Fatal("invalid date accepted", raw)
		}
	}
	d = Date{Time: time.Date(2026, 11, 1, 23, 0, 0, 0, time.FixedZone("test", -5*3600))}
	raw, e := json.Marshal(d)
	if e != nil || string(raw) != `"2026-11-01"` {
		t.Fatal("calendar day changed", string(raw), e)
	}
}
