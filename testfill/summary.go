package testfill

import "strings"

// Summary counts test attempts independently from crawl/navigation results.
// HTTP success and JSON responses alone do not confirm a valid API.
type Summary struct {
	Generated           int                 `json:"generated"`
	Filled              int                 `json:"filled"`
	Sent                int                 `json:"sent"`
	Skipped             int                 `json:"skipped"`
	Unresolved          int                 `json:"unresolved"`
	Failed              int                 `json:"failed"`
	Templates           int                 `json:"templates"`
	TemplatesFilled     int                 `json:"templates_filled"`
	TemplatesSent       int                 `json:"templates_sent"`
	TemplatesUnresolved int                 `json:"templates_unresolved"`
	ResponseKinds       map[string]int      `json:"response_kinds,omitempty"`
	SkipReasons         map[string]int      `json:"skip_reasons,omitempty"`
	Interfaces          int                 `json:"interfaces"`
	InterfacesTested    int                 `json:"interfaces_tested"`
	InterfaceCoverage   []InterfaceCoverage `json:"interface_coverage,omitempty"`
}

type InterfaceCoverage struct {
	InterfaceID    string `json:"interface_id"`
	Requested      int    `json:"requested"`
	Generated      int    `json:"generated"`
	Sent           int    `json:"sent"`
	Skipped        int    `json:"skipped"`
	Unresolved     int    `json:"unresolved"`
	GenerationNote string `json:"generation_note,omitempty"`
}

func Summarize(cfs []Confirmation) Summary {
	s := Summary{Generated: len(cfs), ResponseKinds: map[string]int{}, SkipReasons: map[string]int{}}
	byInterface := map[string]int{}
	for _, c := range cfs {
		id := c.InterfaceID
		if id == "" {
			raw := c.FromURL
			if raw == "" {
				raw = c.URL
			}
			id = interfaceKey(c.Method, raw)
		}
		index, exists := byInterface[id]
		if !exists {
			index = len(s.InterfaceCoverage)
			byInterface[id] = index
			s.InterfaceCoverage = append(s.InterfaceCoverage, InterfaceCoverage{InterfaceID: id, Requested: c.CaseLimit})
		}
		coverage := &s.InterfaceCoverage[index]
		coverage.Generated++
		coverage.GenerationNote = c.GenerationNote
		if c.Sent {
			coverage.Sent++
		} else {
			coverage.Skipped++
		}
		if c.UnresolvedReason != "" || strings.HasPrefix(c.SkipReason, "unresolved_template:") {
			coverage.Unresolved++
		}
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
	s.Interfaces = len(s.InterfaceCoverage)
	for _, coverage := range s.InterfaceCoverage {
		if coverage.Sent > 0 {
			s.InterfacesTested++
		}
	}
	return s
}
