package winres

import (
	"encoding/binary"
	"strconv"
	"strings"
	"unicode/utf16"
)

const (
	typeVersion = 16
	versionID   = 1 // VS_VERSION_INFO
)

// VersionInfo, dosya özelliklerinde ("Ayrıntılar") görünen bilgiler.
type VersionInfo struct {
	Version   string // tam sürüm metni, ör. v0.19.0
	Product   string
	File      string // dosyanın özgün adı
	Copyright string
}

// ParseVersion, vX.Y.Z ile başlayan bir sürümün Windows'un istediği dört
// sayısı. Etiketsiz bir derlemenin (commit özeti, "ci-…") sayısı yoktur: sıfır.
func ParseVersion(v string) [4]uint16 {
	rest, ok := strings.CutPrefix(v, "v")
	if !ok {
		return [4]uint16{}
	}
	core, _, _ := strings.Cut(rest, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return [4]uint16{}
	}
	var out [4]uint16
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return [4]uint16{}
		}
		out[i] = uint16(n)
	}
	return out
}

func utf16z(s string) []byte {
	var b []byte
	for _, u := range append(utf16.Encode([]rune(s)), 0) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

func pad4(b []byte) []byte { return append(b, make([]byte, align(len(b), 4)-len(b))...) }

// versionBlock, VS_VERSIONINFO ağacının bir düğümü. Metin değerin boyu
// UTF-16 birimiyle, ikili değerinki baytla yazılır.
func versionBlock(key string, text bool, value []byte, children ...[]byte) []byte {
	valueLen, typ := len(value), uint16(0)
	if text {
		valueLen, typ = len(value)/2, 1
	}
	b := []byte{0, 0} // düğümün boyu, en sonda yazılır
	b = binary.LittleEndian.AppendUint16(b, uint16(valueLen))
	b = binary.LittleEndian.AppendUint16(b, typ)
	b = append(b, utf16z(key)...)
	b = append(pad4(b), value...)
	for _, c := range children {
		b = append(pad4(b), c...)
	}
	binary.LittleEndian.PutUint16(b, uint16(len(b)))
	return b
}

// data, VS_VERSIONINFO kaynağının baytları.
func (v *VersionInfo) data() []byte {
	n := ParseVersion(v.Version)
	ms, ls := uint32(n[0])<<16|uint32(n[1]), uint32(n[2])<<16|uint32(n[3])
	var fixed []byte
	for _, x := range []uint32{
		0xFEEF04BD, 0x00010000, // imza, yapı sürümü
		ms, ls, ms, ls, // dosya ve ürün sürümü
		0x3F, 0, // bayrak maskesi, bayraklar
		0x00040004, 1, 0, // Windows NT, uygulama, alt tür yok
		0, 0, // tarih yok: çıktı belirlenimci kalsın
	} {
		fixed = binary.LittleEndian.AppendUint32(fixed, x)
	}
	var fields [][]byte
	for _, kv := range [][2]string{
		{"CompanyName", v.Product},
		{"FileDescription", v.Product},
		{"FileVersion", v.Version},
		{"InternalName", v.Product},
		{"LegalCopyright", v.Copyright},
		{"OriginalFilename", v.File},
		{"ProductName", v.Product},
		{"ProductVersion", v.Version},
	} {
		fields = append(fields, versionBlock(kv[0], true, utf16z(kv[1])))
	}
	// 0409 İngilizce (ABD), 04b0 Unicode.
	table := versionBlock("StringFileInfo", true, nil, versionBlock("040904b0", true, nil, fields...))
	lang := versionBlock("VarFileInfo", true, nil, versionBlock("Translation", false, []byte{0x09, 0x04, 0xb0, 0x04}))
	return versionBlock("VS_VERSION_INFO", false, fixed, table, lang)
}
