package main

import "strings"

func exportGroupNames(names [2]string) [2]string {
	defaults := [2]string{"Group A", "Group B"}
	for i := range names {
		if strings.TrimSpace(names[i]) == "" {
			names[i] = defaults[i]
		}
	}
	return names
}

func exportGroupName(group int, names [2]string) string {
	if group >= 0 && group < 2 {
		return names[group]
	}
	return "Non"
}

func exportGroupCode(group int) int {
	if group < 0 {
		return 2
	}
	return group
}
func allSubjectsNon(d *Dataset, c Config) bool {
	if d == nil || len(d.Subjects) == 0 {
		return false
	}
	groups := map[string]int{}
	for _, s := range d.Subjects {
		groups[s.ID] = s.Group
	}
	for _, v := range c.Assignments {
		if _, ok := groups[v.ID]; ok {
			groups[v.ID] = v.Group
		}
	}
	for _, g := range groups {
		if g >= 0 {
			return false
		}
	}
	return true
}
