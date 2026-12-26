package cera

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestScopedSemanticTree(t *testing.T) {
	doc := editOpen(t, structFile("/StructTreeRoot 20 0 R", map[int]string{
		22: "<</S /Heading1 /Pg 3 0 R /K 0 /Lang (en-US) /Alt (Heading explanation) /E (Expansion)>>",
		23: "<</S /Para /Pg 3 0 R /K [1 2 <</Type /MCR /Pg 4 0 R /MCID 0>>] /ActualText (secret) /Alt (hidden)>>",
	}))
	idx := NewTextIndex(doc, TextOptions{ClipToBox: true}, 4)
	nodes, err := idx.SemanticTree(t.Context(), []int{0})
	if err != nil {
		t.Fatal(err)
	}
	if idx.pages[1] != nil {
		t.Fatal("read outside selected page")
	}
	var heading, paragraph bool
	for i, n := range nodes {
		if n.Parent >= i || n.Alt == "hidden" {
			t.Fatal(n)
		}
		if n.Role == "H1" {
			heading = n.Lang == "en-US" && n.Alt == "Heading explanation" && n.Expansion == "Expansion" && nodes[n.Parent].Role == "Document"
			p, _ := idx.Page(t.Context(), 0)
			r, err := p.QuoteSubrange(n.Parts[0].Range, 1, 4)
			if err != nil || p.QuoteOf(r, 0).Exact != "itl" {
				t.Fatal(r, err)
			}
			if _, err = p.QuoteSubrange(n.Parts[0].Range, 1, 6); err == nil {
				t.Fatal("overflow")
			}
		}
		if n.Role == "P" && !n.Inferred {
			paragraph = n.Partial
		}
		for _, v := range n.Parts {
			if v.Page != 0 || strings.Contains(v.Text, "secret") {
				t.Fatal(v)
			}
		}
	}
	if !heading || !paragraph {
		t.Fatal(nodes)
	}
	both, err := idx.SemanticTree(t.Context(), []int{0, 1})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, n := range both {
		if n.Role == "P" && len(n.Parts) > 1 && n.Parts[0].Page == 0 && n.Parts[len(n.Parts)-1].Page == 1 && n.Alt == "" {
			found = true
		}
	}
	if !found {
		t.Fatal(both)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := idx.SemanticTree(ctx, []int{0}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestSemanticInference(t *testing.T) {
	const first = "Chapter 1"
	part := func(n int, s string) semanticPassage { return semanticPassage{SemanticPart{Page: n, Text: s}, 12} }
	nodes := inferSemantic(nil, []semanticPassage{part(0, first), part(0, "differ-"), part(1, "ence"), part(1, "• Item"), part(1, "• Two"), part(1, "1.2 Detail"), part(1, "1.3 Other")})
	if nodes[1].Role != "H1" || len(nodes[2].Parts) != 2 || nodes[3].Role != "L" || nodes[5].Parent != 3 || nodes[6].Parent != 1 || nodes[7].Parent != 1 {
		t.Fatal(nodes)
	}
	partial := inferSemantic(nil, []semanticPassage{part(3, "5.1 First"), part(3, "5.2 Next")})
	if partial[2].Parent != 0 {
		t.Fatal(partial)
	}
	gap := inferSemantic(nil, []semanticPassage{part(0, first), part(0, "differ-"), part(2, "ence")})
	if len(gap[2].Parts) != 1 || gap[3].Parent != 0 {
		t.Fatal(gap)
	}
}

func TestSemanticHeaders(t *testing.T) {
	doc := editOpen(t, tableFile())
	ctx := t.Context()
	table, err := doc.Table(ctx, doc.Structure().Elems[0].Kids[0].Elem)
	if err != nil {
		t.Fatal(err)
	}
	links, err := table.HeaderLinks(ctx, 256)
	if err != nil {
		t.Fatal(err)
	}
	count, row, explicit := 0, false, false
	for _, l := range links {
		if l.Row == 2 && l.Column == 1 {
			count++
		}
		if l.Row == 3 && l.Column == 1 && l.HeaderColumn == 0 && l.HeaderRow == 2 && l.AlongRow {
			row = true
		}
		if l.Row == 2 && l.Column == 4 && l.Explicit && l.HeaderColumn == 4 {
			explicit = true
		}
	}
	if count != 3 || !row || !explicit {
		t.Fatal(links)
	}
	if _, err := table.HeaderLinks(ctx, 1); err == nil {
		t.Fatal("missing limit")
	}
}
