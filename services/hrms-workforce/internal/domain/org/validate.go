package org

import (
	"regexp"
	"strings"

	"github.com/SandeepHemba/HRMS/shared/domerr"
)

var (
	codeRe   = regexp.MustCompile(`^[A-Z0-9_-]{1,20}$`)
	prefixRe = regexp.MustCompile(`^[A-Z0-9]{1,6}$`)
	hhmmRe   = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
)

func normCode(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

func validName(v map[string]string, field, s string) string {
	s = strings.TrimSpace(s)
	if n := len([]rune(s)); n < 1 || n > 120 {
		v[field] = "must be 1-120 characters"
	}
	return s
}

func validCode(v map[string]string, s string) string {
	s = normCode(s)
	if !codeRe.MatchString(s) {
		v["code"] = "1-20 characters: A-Z, 0-9, _ or -"
	}
	return s
}

func validPrefix(v map[string]string, s string) string {
	s = normCode(s)
	if !prefixRe.MatchString(s) {
		v["id_prefix"] = "1-6 characters: A-Z or 0-9"
	}
	return s
}

func fail(v map[string]string) error {
	if len(v) > 0 {
		return domerr.Validation(v)
	}
	return nil
}

// normalise validates the shift fields and fills defaults (10/240/480 minutes, Sunday
// off). When keep is set (an update) its values are the defaults instead.
func (in ShiftInput) normalise(v map[string]string, keep *Shift) ShiftSpec {
	var s ShiftSpec
	startOK := hhmmRe.MatchString(in.StartTime)
	if startOK {
		s.Start = in.StartTime
	} else {
		v["start_time"] = "use HH:MM (24-hour)"
	}
	endOK := hhmmRe.MatchString(in.EndTime)
	if endOK {
		s.End = in.EndTime
	} else {
		v["end_time"] = "use HH:MM (24-hour)"
	}
	if endOK && s.Start == s.End {
		v["end_time"] = "must differ from start_time"
	}
	s.Grace, s.Half, s.Full = 10, 240, 480
	if keep != nil {
		s.Grace, s.Half, s.Full = int32(keep.GraceInMin), int32(keep.HalfDayMin), int32(keep.FullDayMin)
	}
	if in.GraceInMin != nil {
		s.Grace = int32(*in.GraceInMin)
	}
	if in.HalfDayMin != nil {
		s.Half = int32(*in.HalfDayMin)
	}
	if in.FullDayMin != nil {
		s.Full = int32(*in.FullDayMin)
	}
	if s.Grace < 0 || s.Grace > 180 {
		v["grace_in_min"] = "0-180"
	}
	if s.Half < 1 || s.Half > 1440 {
		v["half_day_min"] = "1-1440"
	}
	if s.Full < s.Half || s.Full > 1440 {
		v["full_day_min"] = "must be >= half_day_min and <= 1440"
	}
	s.WeeklyOff = []int{0}
	if keep != nil {
		s.WeeklyOff = append([]int(nil), keep.WeeklyOff...)
	}
	if in.WeeklyOff != nil {
		s.WeeklyOff = s.WeeklyOff[:0]
		seen := map[int]bool{}
		for _, d := range in.WeeklyOff {
			if d < 0 || d > 6 {
				v["weekly_off"] = "days must be 0 (Sunday) to 6 (Saturday)"
				break
			}
			if !seen[d] {
				seen[d] = true
				s.WeeklyOff = append(s.WeeklyOff, d)
			}
		}
	}
	return s
}
