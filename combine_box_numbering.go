package main

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

type BoxRenumbering struct {
	RunOrder                                             int
	Run, File, Subject, Animal, OriginalBox, CombinedBox string
	Changed, Retained                                    bool
}

// BOX is the cage number, not the biological animal identifier. Keep subject
// IDs, source records, group assignments and masses unchanged.
func numericBox(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if n, e := strconv.ParseInt(s, 10, 64); e == nil && n >= 0 {
		return n, true
	}
	// Spreadsheet exports sometimes spell an integer BOX as e.g. "1.0".
	f, e := strconv.ParseFloat(s, 64)
	if e == nil && finite(f) && f >= 0 && f <= 1<<53-1 && f == math.Trunc(f) {
		return int64(f), true
	}
	return 0, false
}

func boxSubjectLess(a, b Subject) bool {
	an, aNumeric := numericBox(a.Cage)
	bn, bNumeric := numericBox(b.Cage)
	if aNumeric != bNumeric {
		return aNumeric
	}
	if aNumeric && an != bn {
		return an < bn
	}
	return a.ID < b.ID
}

func renumberCombinedBoxes(src *Dataset, choices []RunChoice, outputTemplates map[string]Subject, output []Record) ([]BoxRenumbering, []string, error) {
	runs := map[string]Run{}
	for _, r := range src.Runs {
		runs[r.ID] = r
	}
	ordered := append([]RunChoice(nil), choices...)
	// Original experiment time determines the first batch, even if the files
	// were selected in reverse order or aligned onto the same calendar date.
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := mustTime(runs[ordered[i].ID].Start), mustTime(runs[ordered[j].ID].Start)
		if !a.Equal(b) {
			return a.Before(b)
		}
		return ordered[i].Order < ordered[j].Order
	})
	retained := map[string]bool{}
	for _, r := range output {
		retained[r.Subject] = true
	}
	byRun := map[string][]Subject{}
	for _, s := range src.Subjects {
		byRun[s.Run] = append(byRun[s.Run], s)
	}
	var mappings []BoxRenumbering
	var warnings []string
	lastBox := int64(-1)
	for order, choice := range ordered {
		subjects := append([]Subject(nil), byRun[choice.ID]...)
		sort.SliceStable(subjects, func(i, j int) bool {
			return boxSubjectLess(subjects[i], subjects[j])
		})
		if order == 0 {
			for _, s := range subjects {
				if n, ok := numericBox(s.Cage); ok && n > lastBox {
					lastBox = n
				}
			}
			if lastBox < 0 {
				lastBox = int64(len(subjects))
				if len(ordered) > 1 {
					warnings = append(warnings, "最早Run没有可识别的非负整数BOX；保留其原BOX，后续编号从该Run动物数+1开始。")
				}
			}
		}
		// Allocate from the complete source animal table. Cropping a different
		// time window must not assign one animal another animal's BOX number.
		for _, s := range subjects {
			box := s.Cage
			if order > 0 {
				if lastBox == math.MaxInt64 {
					return nil, nil, fmt.Errorf("BOX编号已达到整数上限，无法继续编号")
				}
				lastBox++
				box = strconv.FormatInt(lastBox, 10)
			}
			mappings = append(mappings, BoxRenumbering{RunOrder: order + 1, Run: s.Run, File: s.File, Subject: s.ID, Animal: s.Animal, OriginalBox: s.Cage, CombinedBox: box, Changed: box != s.Cage, Retained: retained[s.ID]})
			if template, ok := outputTemplates[s.ID]; ok {
				template.Cage = box
				outputTemplates[s.ID] = template
			}
		}
	}
	return mappings, warnings, nil
}
