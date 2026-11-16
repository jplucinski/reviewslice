package walk

import "testing"

func TestPacketsAndParse(t *testing.T) {
	body := ""
	for i := 0; i < 30; i++ {
		body += "line\n"
	}
	files := []Indexed{{
		Path: "A.java",
		Before: &SideText{Hash: "b", Text: "a"},
		After:  &SideText{Hash: "h", Text: body},
		Symbols: func() []string {
			out := make([]string, 25)
			for i := range out {
				out[i] = "S"
			}
			return out
		}(),
	}}
	packets := BuildPackets(files, map[string]string{"A.java": "f1"})
	if len(packets) != 1 || len(packets[0].Files) != 1 {
		t.Fatalf("packets %+v", packets)
	}
	file := packets[0].Files[0]
	if file.ID != "f1" || len(file.Symbols) != 20 || !file.Truncated {
		t.Fatalf("file %+v", file)
	}
	if _, err := ParseBatch(`{"schemaVersion":"1.0","files":[{"id":"f1","summary":"renamed","status":"interpretation"}]}`, packets[0]); err != nil {
		t.Fatal(err)
	}
	cases := []string{
		`{"schemaVersion":"1.0","files":[{"id":"nope","summary":"x","status":"interpretation"}]}`,
		`{"schemaVersion":"1.0","files":[{"id":"f1","summary":"x","status":"interpretation","path":"other.java"}]}`,
		`{"schemaVersion":"1.0","files":[{"id":"f1","summary":"x"}]}`,
		`{"schemaVersion":"1.0","authorKind":"HUMAN","files":[{"id":"f1","summary":"x","status":"interpretation"}]}`,
		`{"schemaVersion":"1.0","files":[{"id":"f1","summary":"x","status":"PASSED"}]}`,
		`not-json`,
	}
	for _, raw := range cases {
		if _, err := ParseBatch(raw, packets[0]); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	note, err := ParseBatch(`{"schemaVersion":"1.0","questions":[{"id":"q1","title":"why","summary":"because","targetId":"ch"}]}`, packets[0])
	if err != nil || note.Questions[0].Status != "hypothesis" {
		t.Fatalf("question %+v err %v", note.Questions, err)
	}
	huge := Indexed{Path: "wide.java", After: &SideText{Hash: "h", Text: long('x', 12000)}}
	small := Indexed{Path: "tiny.java", After: &SideText{Hash: "h", Text: "class T {}"}}
	split := BuildPackets([]Indexed{huge, small}, map[string]string{"wide.java": "f1", "tiny.java": "f2"})
	if len(split) != 2 {
		t.Fatalf("split %d", len(split))
	}
}

func long(c byte, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = c
	}
	return string(b)
}