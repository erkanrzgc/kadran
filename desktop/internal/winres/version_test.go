package winres

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func TestParseVersion(t *testing.T) {
	for in, want := range map[string][4]uint16{
		"v0.19.0":                 {0, 19, 0, 0},
		"v1.2.3-4-gabcdef0-dirty": {1, 2, 3, 0},
		"v65535.0.1":              {65535, 0, 1, 0},
		"v65536.0.1":              {},
		"0b1c41f":                 {},
		"1234567":                 {},
		"ci-0123456789ab":         {},
		"v1.2":                    {},
		"v1.2.x":                  {},
		"":                        {},
	} {
		if got := ParseVersion(in); got != want {
			t.Errorf("%q: %v, beklenen %v", in, got, want)
		}
	}
}

// block, VS_VERSIONINFO ağacının bir düğümü: Windows'un okuduğu yerleşim.
type block struct {
	key      string
	text     string
	value    []byte
	children []block
}

func parseBlock(t *testing.T, b []byte) (block, int) {
	t.Helper()
	le := binary.LittleEndian
	length, valueLen, typ := int(le.Uint16(b)), int(le.Uint16(b[2:])), le.Uint16(b[4:])
	if length > len(b) || length < 6 {
		t.Fatalf("düğüm boyu %d, kalan %d", length, len(b))
	}
	var key []uint16
	at := 6
	for ; le.Uint16(b[at:]) != 0; at += 2 {
		key = append(key, le.Uint16(b[at:]))
	}
	at = align(at+2, 4)
	n := block{key: string(utf16.Decode(key))}
	if typ == 1 {
		var text []uint16
		for i := range valueLen {
			text = append(text, le.Uint16(b[at+2*i:]))
		}
		if valueLen > 0 {
			if text[valueLen-1] != 0 {
				t.Fatalf("%s: metin sıfırla bitmiyor", n.key)
			}
			n.text = string(utf16.Decode(text[:valueLen-1]))
		}
		at += 2 * valueLen
	} else {
		n.value = b[at : at+valueLen]
		at += valueLen
	}
	for at = align(at, 4); at < length; {
		child, size := parseBlock(t, b[at:length])
		n.children = append(n.children, child)
		at = align(at+size, 4)
	}
	return n, length
}

func TestVersionResource(t *testing.T) {
	ico, manifest := inputs(t)
	info := &VersionInfo{Version: "v0.19.2", Product: "Kadran", File: "Kadran.exe", Copyright: "Copyright 2026 erkanrzgc"}
	obj, err := Build(ico, manifest, info)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Build(ico, manifest, info)
	if err != nil || !bytes.Equal(obj, again) {
		t.Fatalf("çıktı belirlenimci değil (%v)", err)
	}
	f, err := pe.NewFile(bytes.NewReader(obj))
	if err != nil {
		t.Fatal(err)
	}
	sec, err := f.Sections[0].Data()
	if err != nil {
		t.Fatal(err)
	}
	at, size := resolve(t, sec, typeVersion, versionID)
	root, length := parseBlock(t, sec[at:at+size])
	if root.key != "VS_VERSION_INFO" || length != size || len(root.children) != 2 {
		t.Fatalf("kök %q, boy %d/%d, %d çocuk", root.key, length, size, len(root.children))
	}
	le := binary.LittleEndian
	if len(root.value) != 52 || le.Uint32(root.value) != 0xFEEF04BD {
		t.Fatalf("sabit bilgi: %x", root.value)
	}
	for _, off := range []int{8, 16} { // dosya, sonra ürün sürümü
		if ms, ls := le.Uint32(root.value[off:]), le.Uint32(root.value[off+4:]); ms != 19 || ls != 2<<16 {
			t.Errorf("sayısal sürüm %x %x", ms, ls)
		}
	}
	table := root.children[0].children[0]
	if root.children[0].key != "StringFileInfo" || table.key != "040904b0" {
		t.Fatalf("metin tablosu %q / %q", root.children[0].key, table.key)
	}
	got := map[string]string{}
	for _, s := range table.children {
		got[s.key] = s.text
	}
	for key, want := range map[string]string{
		"ProductName": "Kadran", "FileDescription": "Kadran", "CompanyName": "Kadran",
		"ProductVersion": "v0.19.2", "FileVersion": "v0.19.2",
		"OriginalFilename": "Kadran.exe", "LegalCopyright": "Copyright 2026 erkanrzgc",
	} {
		if got[key] != want {
			t.Errorf("%s = %q, beklenen %q", key, got[key], want)
		}
	}
	tr := root.children[1].children[0]
	if root.children[1].key != "VarFileInfo" || tr.key != "Translation" || !bytes.Equal(tr.value, []byte{0x09, 0x04, 0xb0, 0x04}) {
		t.Errorf("dil: %+v", root.children[1])
	}
}
