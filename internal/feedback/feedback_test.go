package feedback

import "testing"

func TestSniff(t *testing.T) {
	cases := []struct {
		name string
		head []byte
		kind AttachmentKind
		ext  string
		ok   bool
	}{
		{"png", []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}, KindScreenshot, "png", true},
		{"jpg", []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0, 0, 0}, KindScreenshot, "jpg", true},
		{"gif", []byte{'G', 'I', 'F', '8', '9', 'a'}, KindScreenshot, "gif", true},
		{"webp", []byte{'R', 'I', 'F', 'F', 0, 0, 0, 0, 'W', 'E', 'B', 'P'}, KindScreenshot, "webp", true},
		{"mp4", []byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, KindVideo, "mp4", true},
		{"webm", []byte{0x1A, 0x45, 0xDF, 0xA3}, KindVideo, "webm", true},
		{"unknown", []byte("plain text"), "", "", false},
	}
	for _, c := range cases {
		kind, ext, ok := Sniff(c.head)
		if kind != c.kind || ext != c.ext || ok != c.ok {
			t.Errorf("%s: Sniff = (%q,%q,%v), want (%q,%q,%v)",
				c.name, kind, ext, ok, c.kind, c.ext, c.ok)
		}
	}
}

func TestAllowedExtension(t *testing.T) {
	if !AllowedExtension(KindScreenshot, "png") {
		t.Error("png should be an allowed screenshot extension")
	}
	if AllowedExtension(KindScreenshot, "exe") {
		t.Error("exe must not be allowed")
	}
	if !AllowedExtension(KindVideo, "mp4") {
		t.Error("mp4 should be an allowed video extension")
	}
	if AllowedExtension(KindVideo, "jpg") {
		t.Error("jpg must not be a video extension")
	}
}

func TestStatusValid(t *testing.T) {
	for _, s := range []Status{StatusNew, StatusProcessing, StatusResolved} {
		if !s.Valid() {
			t.Errorf("%q should be valid", s)
		}
	}
	if Status("bogus").Valid() {
		t.Error("bogus should be invalid")
	}
}
