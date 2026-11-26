package ini

import "testing"

func TestLiteralValues(t *testing.T) {
	values, err := Parse([]byte("\ufeff# note\r\n  ; note\r\nid = a#b;c\\d=e\r\nempty=\n"))
	if err != nil || values["id"] != "a#b;c\\d=e" || values["empty"] != "" {
		t.Fatal(values, err)
	}
	for _, data := range [][]byte{[]byte("line without equals"), []byte(" =value"), {0xff}} {
		if _, err := Parse(data); err == nil {
			t.Fatalf("accepted %q", data)
		}
	}
}
