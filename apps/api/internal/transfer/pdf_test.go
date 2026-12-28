package transfer

import "testing"

// R7-F10: assets are staged as <attachment id><extension>, so two blobs with
// the same file name can never overwrite each other. The extension comes from
// the stored file name, lower-cased and only if it is letters and digits.
func TestStageName(t *testing.T) {
	idA := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	idB := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"

	// The finding itself: two attachments both named image.png.
	a := stageName(idA, "image.png")
	b := stageName(idB, "image.png")
	if a == b {
		t.Fatalf("same stored name overwrites: %q and %q", a, b)
	}

	cases := []struct{ id, stored, want string }{
		{idA, "image.png", idA + ".png"},
		{idB, "PHOTO.PNG", idB + ".png"},     // lower-cased
		{idA, "noext", idA},                  // no extension stays bare
		{idB, ".hidden", idB},                // leading dot is not an extension
		{idA, "file.weird!name", idA},        // not letters and digits
		{idB, "archive.tar.gz", idB + ".gz"}, // only the last part
	}
	for _, c := range cases {
		if got := stageName(c.id, c.stored); got != c.want {
			t.Errorf("stageName(%q, %q) = %q, want %q", c.id, c.stored, got, c.want)
		}
	}
}
