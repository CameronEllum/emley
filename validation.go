package main

import (
	"fmt"
	"strings"
)

// validateResult checks a front-page extraction against the recipe's declared
// expectations. Health uses these issues to mark a provider "suspect" instead
// of silently showing a wrong page.
func validateResult(res *PageResult, cfg map[string]any) []string {
	if res == nil || res.Type != PageTypeIndex {
		return nil
	}
	var issues []string
	n := len(res.Cards)

	if min := cfgInt(cfg, "min_cards"); min > 0 && n < min {
		issues = append(issues, fmt.Sprintf("only %d cards (min %d)", n, min))
	}
	if max := cfgInt(cfg, "max_cards"); max > 0 && n > max {
		issues = append(issues, fmt.Sprintf("%d cards (max %d)", n, max))
	}

	markers := cfgStrings(cfg, "promo_markers")
	if len(markers) > 0 {
		seen := map[string]bool{}
		for _, card := range res.Cards {
			haystack := strings.ToLower(card.Title + " " + card.Snippet)
			for _, marker := range markers {
				key := strings.ToLower(strings.TrimSpace(marker))
				if key == "" || seen[key] {
					continue
				}
				if strings.Contains(haystack, key) {
					issues = append(issues, "promo: "+marker)
					seen[key] = true
				}
			}
			if len(issues) >= 4 {
				return issues
			}
		}
	}
	return issues
}
