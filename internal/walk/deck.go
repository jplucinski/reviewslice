package walk

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/jedrz/changegraph/internal/review"
)

type CardKind string

const (
	CardSummary  CardKind = "summary"
	CardRisk     CardKind = "risk"
	CardQuestion CardKind = "question"
	CardHunk     CardKind = "hunk"
	CardDecision CardKind = "decision"
	CardError    CardKind = "error"
)

type Card struct {
	Kind             CardKind
	NodeID           string
	Title            string
	Body             string
	Path             string
	Hunk             int
	SourceLine       int
	Cont             bool
	Diff, Base, Head string
}

type Anchor struct {
	Kind, NodeID, Path string
	Hunk, Line         int
}

func Deck(g review.Graph, blobs map[string]Blob, width, height int) []Card {
	if width < 1 {
		width = 1
	}
	bodyRows := height - 1
	if bodyRows < 1 {
		bodyRows = 1
	}

	var cards []Card
	var ch *review.Node
	for i := range g.Nodes {
		if g.Nodes[i].ID == "ch" {
			ch = &g.Nodes[i]
			break
		}
	}
	if ch == nil {
		return nil
	}

	fileCount := 0
	for _, n := range g.Nodes {
		if n.Type == review.NodeTypeBehavior {
			fileCount++
		}
	}
	summaryBody := strings.Join([]string{
		ch.Title,
		ch.Summary,
		fmt.Sprintf("%d plików", fileCount),
		g.Snapshot.BaseSHA,
		g.Snapshot.HeadSHA,
		string(ch.Provenance.Status),
	}, "\n")
	cards = append(cards, splitTextCards(CardSummary, "ch", ch.Title, summaryBody, "", 0, bodyRows, width)...)

	var risks, questions []review.Node
	for _, n := range g.Nodes {
		switch n.Type {
		case review.NodeTypeRisk:
			risks = append(risks, n)
		case review.NodeTypeQuestion:
			questions = append(questions, n)
		}
	}
	sort.Slice(risks, func(i, j int) bool { return risks[i].ID < risks[j].ID })
	sort.Slice(questions, func(i, j int) bool { return questions[i].ID < questions[j].ID })
	for _, n := range risks {
		body := strings.Join([]string{n.Title, n.Summary}, "\n")
		cards = append(cards, splitTextCards(CardRisk, string(n.ID), n.Title, body, "", 0, bodyRows, width)...)
	}
	for _, n := range questions {
		body := strings.Join([]string{n.Title, n.Summary}, "\n")
		cards = append(cards, splitTextCards(CardQuestion, string(n.ID), n.Title, body, "", 0, bodyRows, width)...)
	}

	hunkNo := 0
	for _, n := range g.Nodes {
		if n.Type != review.NodeTypeBehavior {
			continue
		}
		id := string(n.ID)
		path := n.Title
		blob, ok := blobs[id]
		if !ok {
			cards = append(cards, splitTextCards(CardError, id, path, "brak blobu", path, 0, bodyRows, width)...)
			continue
		}
		if blob.Err != "" {
			cards = append(cards, splitTextCards(CardError, id, path, blob.Err, path, 0, bodyRows, width)...)
			continue
		}
		diff := Unified(blob.Before, blob.After)
		if diff == "" {
			hunkNo++
			cards = append(cards, hunkCards(id, path, n.Summary, path, hunkNo, "brak diffa", bodyRows, width, false)...)
			continue
		}
		for _, hunk := range splitUnifiedHunks(diff) {
			hunkNo++
			cards = append(cards, hunkCards(id, path, n.Summary, path, hunkNo, hunk, bodyRows, width, true)...)
		}
	}

	cards = append(cards, Card{
		Kind: CardDecision, NodeID: "ch", Title: "Decyzja",
	})
	return cards
}

func splitUnifiedHunks(diff string) []string {
	lines := strings.Split(diff, "\n")
	var hunks []string
	var cur []string
	for _, line := range lines {
		if strings.HasPrefix(line, "@@") {
			if len(cur) > 0 {
				hunks = append(hunks, strings.TrimRight(strings.Join(cur, "\n"), "\n"))
			}
			cur = []string{line}
			continue
		}
		if len(cur) > 0 {
			cur = append(cur, line)
		}
	}
	if len(cur) > 0 {
		hunks = append(hunks, strings.TrimRight(strings.Join(cur, "\n"), "\n"))
	}
	return hunks
}

func hunkCards(nodeID, path, summary, titlePath string, hunkNo int, diff string, bodyRows, width int, numbered bool) []Card {
	summaryLine := path
	if s := strings.Split(summary, "\n"); summary != "" && len(s) > 0 && s[0] != "" {
		summaryLine = s[0]
	}
	headN := hunkNo
	if !numbered {
		headN = 1
	}
	oldStart := 1
	if strings.HasPrefix(diff, "@@") {
		hdr, _, _ := strings.Cut(diff, "\n")
		oldStart, _ = parseHunkHeader(hdr)
	}
	diffLines := diffVisualRows(diff, width)
	var cards []Card
	off := 0
	first := true
	for off < len(diffLines) || first {
		first = false
		cont := off > 0
		header := hunkHeader(path, headN, summaryLine, cont)
		hdrRows := len(header)
		free := bodyRows - hdrRows
		if free < 1 {
			free = 1
		}
		end := off + free
		if end > len(diffLines) {
			end = len(diffLines)
		}
		chunk := diffLines[off:end]
		slice := strings.Join(diffRowTexts(chunk), "\n")
		if end == off && cont {
			break
		}
		if end == off && !cont && diff == "brak diffa" {
			slice = diff
		}
		srcLine := cardSourceLine(chunk, oldStart)
		base, head := diffSides(slice)
		body := strings.Join(append(header, slice), "\n")
		cards = append(cards, Card{
			Kind: CardHunk, NodeID: nodeID, Title: titlePath, Body: body, Path: path,
			Hunk: hunkNo, SourceLine: srcLine, Cont: cont,
			Diff: slice, Base: base, Head: head,
		})
		off = end
		if off >= len(diffLines) {
			break
		}
	}
	if len(cards) == 0 {
		srcLine := firstSourceLine(diff)
		base, head := diffSides(diff)
		header := hunkHeader(path, headN, summaryLine, false)
		body := strings.Join(append(header, diff), "\n")
		cards = append(cards, Card{
			Kind: CardHunk, NodeID: nodeID, Title: titlePath, Body: body, Path: path,
			Hunk: hunkNo, SourceLine: srcLine, Cont: false,
			Diff: diff, Base: base, Head: head,
		})
	}
	return cards
}

type diffRow struct {
	text string
	src  int
}

func diffVisualRows(diff string, width int) []diffRow {
	if diff == "" {
		return nil
	}
	if diff == "brak diffa" {
		var out []diffRow
		for _, t := range wrapText(diff, width) {
			out = append(out, diffRow{text: t, src: 1})
		}
		return out
	}
	lines := strings.Split(diff, "\n")
	var out []diffRow
	oldStart, newStart := 1, 1
	i := 0
	if len(lines) > 0 && strings.HasPrefix(lines[0], "@@") {
		oldStart, newStart = parseHunkHeader(lines[0])
		for _, t := range wrapText(lines[0], width) {
			out = append(out, diffRow{text: t, src: 0})
		}
		i = 1
	}
	oldLine, newLine := oldStart, newStart
	for ; i < len(lines); i++ {
		line := lines[i]
		src := oldLine
		if line != "" {
			switch line[0] {
			case '+':
				src = newLine
			case '-', ' ':
				src = oldLine
			}
		}
		for _, t := range wrapText(line, width) {
			out = append(out, diffRow{text: t, src: src})
		}
		if line == "" {
			continue
		}
		switch line[0] {
		case ' ':
			oldLine++
			newLine++
		case '-':
			oldLine++
		case '+':
			newLine++
		}
	}
	return out
}

func diffRowTexts(rows []diffRow) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.text
	}
	return out
}

func cardSourceLine(rows []diffRow, fallback int) int {
	for _, r := range rows {
		if r.src > 0 {
			return r.src
		}
	}
	if fallback > 0 {
		return fallback
	}
	return 1
}

func hunkHeader(path string, hunkNo int, summaryLine string, cont bool) []string {
	hdr := []string{path, strconv.Itoa(hunkNo), summaryLine}
	if cont {
		hdr = append(hdr, "ciąg dalszy")
	}
	if len(hdr) > 4 {
		hdr = hdr[:4]
	}
	return hdr
}

func splitTextCards(kind CardKind, nodeID, title, body, path string, hunkNo, bodyRows, width int) []Card {
	lines := wrapText(body, width)
	var cards []Card
	for off := 0; off < len(lines); {
		end := off + bodyRows
		if end > len(lines) {
			end = len(lines)
		}
		chunk := strings.Join(lines[off:end], "\n")
		cont := off > 0
		cards = append(cards, Card{
			Kind: kind, NodeID: nodeID, Title: title, Body: chunk, Path: path,
			Hunk: hunkNo, Cont: cont,
		})
		off = end
	}
	if len(cards) == 0 {
		cards = append(cards, Card{Kind: kind, NodeID: nodeID, Title: title, Path: path, Hunk: hunkNo})
	}
	return cards
}

func wrapText(text string, width int) []string {
	if text == "" {
		return nil
	}
	var out []string
	for _, line := range strings.Split(text, "\n") {
		for len(line) > width {
			out = append(out, line[:width])
			line = line[width:]
		}
		out = append(out, line)
	}
	return out
}

func diffSides(diff string) (base, head string) {
	var bLines, hLines []string
	for _, line := range strings.Split(diff, "\n") {
		if line == "" {
			bLines = append(bLines, line)
			hLines = append(hLines, line)
			continue
		}
		switch line[0] {
		case '+':
			hLines = append(hLines, line)
		case '-':
			bLines = append(bLines, line)
		default:
			bLines = append(bLines, line)
			hLines = append(hLines, line)
		}
	}
	return strings.Join(bLines, "\n"), strings.Join(hLines, "\n")
}

func firstSourceLine(diff string) int {
	lines := strings.Split(diff, "\n")
	if len(lines) == 0 {
		return 0
	}
	oldStart, newStart := 1, 1
	if strings.HasPrefix(lines[0], "@@") {
		oldStart, newStart = parseHunkHeader(lines[0])
		lines = lines[1:]
	}
	oldLine, newLine := oldStart, newStart
	for _, line := range lines {
		if line == "" {
			continue
		}
		switch line[0] {
		case ' ':
			return oldLine
		case '-':
			return oldLine
		case '+':
			return newLine
		default:
			return oldLine
		}
	}
	return oldStart
}

func parseHunkHeader(hdr string) (oldStart, newStart int) {
	oldStart, newStart = 1, 1
	parts := strings.Fields(hdr)
	for _, p := range parts {
		if strings.HasPrefix(p, "-") {
			rest := strings.TrimPrefix(p, "-")
			rest = strings.TrimSuffix(rest, ",")
			if i := strings.Index(rest, ","); i >= 0 {
				rest = rest[:i]
			}
			oldStart, _ = strconv.Atoi(rest)
		}
		if strings.HasPrefix(p, "+") {
			rest := strings.TrimPrefix(p, "+")
			rest = strings.TrimSuffix(rest, ",")
			if i := strings.Index(rest, ","); i >= 0 {
				rest = rest[:i]
			}
			newStart, _ = strconv.Atoi(rest)
		}
	}
	return oldStart, newStart
}

func Find(cards []Card, anchor Anchor) int {
	if anchor.Kind == "summary" || anchor.Kind == "risk" || anchor.Kind == "question" || anchor.Kind == "decision" {
		for i, c := range cards {
			if string(c.Kind) == anchor.Kind && c.NodeID == anchor.NodeID {
				return i
			}
		}
		return -1
	}
	best := -1
	bestLine := -1
	for i, c := range cards {
		if string(c.Kind) != anchor.Kind || c.NodeID != anchor.NodeID || c.Path != anchor.Path || c.Hunk != anchor.Hunk {
			continue
		}
		if c.SourceLine <= anchor.Line && c.SourceLine >= bestLine {
			best = i
			bestLine = c.SourceLine
		}
	}
	return best
}