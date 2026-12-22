package handlers

import (
	"project/internal/models"
	"time"
)

const financeDate = "2006-01-02"

func finDate(s string) bool {
	d, err := time.Parse(financeDate, s)
	return err == nil && d.Year() >= 1900 && d.Year() <= 2200
}

func validRule(r models.FinSeries) bool {
	if !finDate(r.Plan.Date) || r.Every < 1 || r.Every > 999 || r.Count < 0 || r.Count > 110000 ||
		(r.Until != "" && (!finDate(r.Until) || r.Until < r.Plan.Date || r.Count != 0)) ||
		(r.Weekend != "" && r.Weekend != "prev" && r.Weekend != "next") {
		return false
	}
	switch r.Period {
	case "day":
		return true
	case "week":
		return r.Days > 0 && r.Days < 128
	case "month", "quarter", "year":
		return r.Day >= 0 && r.Day <= 31 && r.Week >= 0 && r.Week <= 5 && r.Weekday >= 0 && r.Weekday <= 6
	}
	return false
}

// Origin is the nominal date. Weekend shifts may put several distinct slots on one day.
func occurrences(r models.FinSeries, through string, visit func(string, string, int) bool) {
	start, _ := time.Parse(financeDate, r.Plan.Date)
	end, _ := time.Parse(financeDate, through)
	step := r.Every
	if r.Period == "quarter" {
		step *= 3
	}
	if r.Period == "year" {
		step *= 12
	}
	count := 0
	for i := 0; ; i++ {
		d := start
		switch r.Period {
		case "day":
			d = start.AddDate(0, 0, i*step)
		case "week":
			d = start.AddDate(0, 0, i)
			if d.After(end) {
				return
			}
			if ((i+(int(start.Weekday())+6)%7)/7)%step != 0 || r.Days&(1<<d.Weekday()) == 0 {
				continue
			}
		default:
			first := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, i*step, 0)
			if first.After(end) {
				return
			}
			last := first.AddDate(0, 1, -1).Day()
			day := r.Day
			if r.Week > 0 {
				day = 1 + (r.Weekday-int(first.Weekday())+7)%7 + 7*(r.Week-1)
				if day > last {
					continue
				}
			} else if day == 0 || day > last {
				day = last
			}
			d = first.AddDate(0, 0, day-1)
		}
		if d.Before(start) {
			continue
		}
		if d.After(end) {
			return
		}
		origin := d.Format(financeDate)
		if (r.Count > 0 && count >= r.Count) || (r.Until != "" && origin > r.Until) || (r.Stop != "" && origin >= r.Stop) {
			return
		}
		if r.Weekend != "" {
			shift := 1
			if r.Weekend == "prev" {
				shift = -1
			}
			for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
				d = d.AddDate(0, 0, shift)
			}
		}
		count++
		if !visit(origin, d.Format(financeDate), count) {
			return
		}
	}
}
