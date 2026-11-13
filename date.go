package justworks

import (
	"encoding/json"
	"fmt"
	"time"
)

// Date is a calendar date. Its embedded Time supports native date arithmetic;
// JSON/query encoding uses YYYY-MM-DD and preserves the chosen calendar day.
type Date struct{ time.Time }

func (d Date) String() string { return d.Time.Format(time.DateOnly) }
func (d Date) MarshalJSON() ([]byte, error) {
	if d.Year() < 1 || d.Year() > 9999 {
		return nil, fmt.Errorf("date year must be between 1 and 9999")
	}
	return json.Marshal(d.String())
}
func (d *Date) UnmarshalJSON(raw []byte) error {
	var text string
	if e := json.Unmarshal(raw, &text); e != nil {
		return fmt.Errorf("expected calendar date string")
	}
	value, e := time.Parse(time.DateOnly, text)
	if e != nil {
		return fmt.Errorf("expected YYYY-MM-DD calendar date")
	}
	d.Time = value
	return nil
}
