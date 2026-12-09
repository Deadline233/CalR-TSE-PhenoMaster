package main

// Resolve the intake interpretation separately for each source file and channel.
// Explicit global/per-file selections take precedence over parser suggestions.
func sourceIntakeModes(d *Dataset, choice string) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, r := range d.Runs {
		m := map[string]string{}
		for _, key := range []string{"feed", "drink"} {
			mode := choice
			if choice == "per-run" {
				mode = r.InputIntakeMode
				if mode != "interval" && mode != "cumulative" {
					mode = r.FeedInputMode
					if key == "drink" {
						mode = r.DrinkInputMode
					}
					if mode == "" {
						mode = r.IntakeSuggestion
					}
				}
			}
			if mode != "cumulative" {
				mode = "interval"
			}
			m[key] = mode
		}
		out[r.ID] = m
	}
	return out
}
