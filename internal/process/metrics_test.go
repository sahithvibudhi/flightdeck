package process

import "testing"

func TestParsePS_SumsGroup(t *testing.T) {
	out := ` 1234  1234   1.5  2048
 1240  1234  10.0  4096
 5678  5678   3.0  1024
	1241	1234	0.5	512
 9999  9999   7.0  8192
`
	g := parsePS(out).lookup(1234)
	if g == nil {
		t.Fatal("expected group 1234")
	}
	if g.cpu != 12.0 {
		t.Errorf("cpu = %v, want 12.0", g.cpu)
	}
	if g.rssKB != 6656 {
		t.Errorf("rssKB = %v, want 6656", g.rssKB)
	}
	if len(g.pids) != 3 {
		t.Errorf("pids = %v, want 3 members", g.pids)
	}
}

func TestParsePS_NonLeaderFallsBackToPid(t *testing.T) {
	out := " 1234  1000   2.0  300\n 1000  1000   1.0  100\n"
	g := parsePS(out).lookup(1234)
	if g == nil || g.cpu != 2.0 || g.rssKB != 300 || len(g.pids) != 1 {
		t.Fatalf("got %+v, want the single process row", g)
	}
}

func TestParsePS_NoMatch(t *testing.T) {
	if g := parsePS(" 5678  5678  3.0  1024\n").lookup(1234); g != nil {
		t.Errorf("expected nil, got %+v", g)
	}
	if g := parsePS("").lookup(1234); g != nil {
		t.Errorf("expected nil for empty output, got %+v", g)
	}
}

func TestParsePS_MalformedLines(t *testing.T) {
	out := "garbage\n 1234\n 1234 1234 1.0\n 1234 1234 x 5\n 1234 1234 2.0 1000\n"
	g := parsePS(out).lookup(1234)
	if g == nil || g.cpu != 2.0 || g.rssKB != 1000 {
		t.Fatalf("got %+v, want only the well-formed line", g)
	}
}
