package cera

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

var (
	semanticHeading = regexp.MustCompile(`^(第[一二三四五六七八九十百零〇0-9]+[章篇节条]|[0-9]+(?:\.[0-9]+){1,5}\.?\s+|(?i:chapter)\s+[0-9]+)`)
	semanticBullet  = regexp.MustCompile(`^(?:[•●▪◦*-]|[0-9]{1,3}[.)、]|[（(][一二三四五六七八九十0-9]+[)）])\s*`)
	semanticCaption = regexp.MustCompile(`^(?:图|表|圖|(?i:fig(?:ure)?\.?|table))\s*[0-9一二三四五六七八九十]`)
)

func inferredLevel(s string, size, body float64) int {
	if len(s) > 240 || strings.ContainsAny(s, "。！？；") {
		return 0
	}
	if match := semanticHeading.FindString(s); match != "" {
		switch {
		case strings.HasSuffix(match, "节"):
			return 2
		case strings.HasSuffix(match, "条"):
			return 3
		default:
			return 1 + strings.Count(strings.TrimSuffix(strings.TrimSpace(match), "."), ".")
		}
	}
	if body > 0 && size >= body*1.6 {
		return 1
	}
	if body > 0 && size >= body*1.25 {
		return 2
	}
	return 0
}

// Keep inferred nodes distinguishable even when only a few passages of a
// tagged document are missing from the structure tree. Join prose across
// page boundaries only on consecutive pages with a continuation signal.
func inferSemantic(out []SemanticNode, loose []semanticPassage) []SemanticNode {
	if len(loose) == 0 {
		return out
	}
	sizes := make([]float64, 0, len(loose))
	for _, b := range loose {
		if b.size > 0 {
			sizes = append(sizes, b.size)
		}
	}
	slices.Sort(sizes)
	body := 0.
	if len(sizes) > 0 {
		body = sizes[(len(sizes)-1)/2]
	}
	root := len(out)
	out = append(out, SemanticNode{Parent: -1, Role: "Document", Inferred: true})
	levels := []int{root}
	ranks := []int{0}
	previous, list := -1, -1
	for _, b := range loose {
		part := b.part
		if previous >= 0 && part.Page > previous+1 {
			levels = levels[:1]
			ranks = ranks[:1]
			list = -1
		}
		parent := levels[len(levels)-1]
		s := strings.TrimSpace(part.Text)
		role := "P"
		level := inferredLevel(s, b.size, body)
		if part.Image {
			role = "Figure"
		} else if level > 0 {
			for ranks[len(ranks)-1] >= level {
				levels = levels[:len(levels)-1]
				ranks = ranks[:len(ranks)-1]
			}
			ranks = append(ranks, level)
			parent = levels[len(levels)-1]
			role = "H" + string(rune('0'+level))
			levels = append(levels, len(out))
		} else if semanticCaption.MatchString(s) {
			role = "Caption"
		} else if semanticBullet.MatchString(s) {
			if list < 0 {
				list = len(out)
				out = append(out, SemanticNode{Parent: parent, Role: "L", Inferred: true})
			}
			role, parent = "LI", list
		}
		if role != "LI" {
			list = -1
		}
		last := &out[len(out)-1]
		if role == "P" && last.Role == "P" && last.Inferred && last.Parent == parent && previous+1 == part.Page {
			prior := strings.TrimSpace(last.Parts[len(last.Parts)-1].Text)
			first, _ := utf8.DecodeRuneInString(s)
			if strings.HasSuffix(prior, "-") || strings.HasSuffix(prior, "，") || strings.HasSuffix(prior, ",") && first >= 'a' && first <= 'z' {
				last.Parts = append(last.Parts, part)
				previous = part.Page
				continue
			}
		}
		previous = part.Page
		out = append(out, SemanticNode{Parent: parent, Role: role, Inferred: true, Parts: []SemanticPart{part}})
	}
	return out
}
