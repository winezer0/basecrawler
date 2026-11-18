package testfill

import "strings"

// Summary counts test attempts independently from crawl/navigation results.
// HTTP success and JSON responses alone do not confirm a valid API.
type Summary struct {
	Generated           int            `json:"generated"`
	Filled              int            `json:"filled"`
	Sent                int            `json:"sent"`
	Skipped             int            `json:"skipped"`
	Unresolved          int            `json:"unresolved"`
	Failed              int            `json:"failed"`
	Templates           int            `json:"templates"`
	TemplatesFilled     int            `json:"templates_filled"`
	TemplatesSent       int            `json:"templates_sent"`
	TemplatesUnresolved int            `json:"templates_unresolved"`
	ResponseKinds       map[string]int `json:"response_kinds,omitempty"`
	SkipReasons         map[string]int `json:"skip_reasons,omitempty"`
}

func Summarize(cfs []Confirmation) Summary {
	s := Summary{Generated: len(cfs), ResponseKinds: map[string]int{}, SkipReasons: map[string]int{}}
	for _, c := range cfs {
		if c.Confidence == "template" {
			s.Templates++
			if c.UnresolvedReason != "" || strings.HasPrefix(c.SkipReason, "unresolved_template:") {
				s.TemplatesUnresolved++
			} else {
				s.TemplatesFilled++
			}
			if c.Sent {
				s.TemplatesSent++
			}
		}
		if c.UnresolvedReason != "" || strings.HasPrefix(c.SkipReason, "unresolved_template:") {
			s.Unresolved++
		} else {
			s.Filled++
		}
		if c.Sent {
			s.Sent++
			if c.Error != "" {
				s.Failed++
			}
		} else {
			s.Skipped++
			s.SkipReasons[c.SkipReason]++
		}
		if c.ResponseKind != "" {
			s.ResponseKinds[c.ResponseKind]++
		}
	}
	return s
}
