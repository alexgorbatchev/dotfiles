package drift

import "testing"

func TestRevertTextEdits(t *testing.T) {
	for _, test := range []struct {
		name, before, after, current, want string
		conflict                           bool
	}{
		{"unrelated edits", "header\ncolor=red\nfooter\n", "header\ncolor=blue\nfooter\n", "# local\nheader\ncolor=blue\nfooter\nmore\n", "# local\nheader\ncolor=red\nfooter\nmore\n", false},
		{"deleted line", "header\nbacklog\nfooter\n", "header\nfooter\n", "header\nfooter\nlocal\n", "header\nbacklog\nfooter\nlocal\n", false},
		{"changed replacement", "header\nred\nfooter", "header\nblue\nfooter", "header\ngreen\nfooter", "header\ngreen\nfooter", true},
		{"ambiguous replacement", "header\nred\nfooter", "header\nblue\nfooter", "header\nblue\nfooter\nheader\nblue\nfooter", "header\nblue\nfooter\nheader\nblue\nfooter", true},
		{"neighboring edits", "one\nkeep\ntwo\n", "first\nkeep\nsecond\n", "first\nkeep\nsecond\n", "one\nkeep\ntwo\n", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			edits, err := TextEdits(test.before, test.after)
			if err != nil {
				t.Fatal(err)
			}
			got, err := RevertTextEdits(test.current, edits)
			if (err != nil) != test.conflict || got != test.want {
				t.Fatalf("got %q with %v, want %q (conflict: %v)", got, err, test.want, test.conflict)
			}
		})
	}
}
