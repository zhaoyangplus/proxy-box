//go:build ignore

// Command gen-stealth-res writes neutral Windows PE resource objects (icon, manifest and
// version info) for the stealth build profile. Run from the repository root:
//
//	go run ./scripts/gen-stealth-res.go -exe MicrosoftEdgeUpdate.exe -out .
//
// It overwrites rsrc_windows_amd64.syso and rsrc_windows_arm64.syso in -out, so the caller
// is responsible for backing up and restoring the official resources.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"
)

const manifestTemplate = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="%s" version="%s.0"/>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security>
      <requestedPrivileges>
        <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
      </requestedPrivileges>
    </security>
  </trustInfo>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
      <supportedOS Id="{1f676c76-80e1-4239-95bb-83d0f6d0da78}"/>
      <supportedOS Id="{4a2f28e3-53b9-4441-ba9c-d69d4a4a6e38}"/>
      <supportedOS Id="{35138b9a-5d96-4fbd-8e2d-a2440225f93a}"/>
    </application>
  </compatibility>
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2</dpiAwareness>
    </windowsSettings>
  </application>
</assembly>
`

func main() {
	outDir := flag.String("out", ".", "output directory for the .syso files")
	exe := flag.String("exe", "MicrosoftEdgeUpdate.exe", "executable file name (OriginalFilename)")
	product := flag.String("product", "Microsoft Edge Update", "ProductName and FileDescription")
	company := flag.String("company", "Microsoft Corporation", "CompanyName")
	version := flag.String("version", "10.0.19041.1", "four-part file/product version")
	flag.Parse()

	ver, err := parseVersion(*version)
	if err != nil {
		fatal(err)
	}
	shortVersion := fmt.Sprintf("%d.%d.%d", ver[0], ver[1], ver[2])
	internal := strings.TrimSuffix(*exe, filepath.Ext(*exe))
	manifest := fmt.Sprintf(manifestTemplate, internal, shortVersion)

	icons := make([][]byte, 0, 7)
	for _, size := range []int{16, 24, 32, 48, 64, 128, 256} {
		blob, err := pngBytes(drawIcon(size))
		if err != nil {
			fatal(err)
		}
		icons = append(icons, blob)
	}
	verInfo := versionInfo(ver, map[string]string{
		"CompanyName":      *company,
		"FileDescription":  *product,
		"FileVersion":      *version,
		"InternalName":     internal,
		"OriginalFilename": *exe,
		"ProductName":      *product,
		"ProductVersion":   *version,
	})

	amd64 := coffResource(0x8664, 0x0003, icons, []byte(manifest), verInfo)
	arm64 := coffResource(0xAA64, 0x0002, icons, []byte(manifest), verInfo)
	if err := os.WriteFile(filepath.Join(*outDir, "rsrc_windows_amd64.syso"), amd64, 0644); err != nil {
		fatal(err)
	}
	if err := os.WriteFile(filepath.Join(*outDir, "rsrc_windows_arm64.syso"), arm64, 0644); err != nil {
		fatal(err)
	}
	fmt.Printf("gen-stealth-res: wrote neutral resources for %s (%s) into %s\n", *exe, *version, *outDir)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func parseVersion(raw string) ([4]uint16, error) {
	var out [4]uint16
	parts := strings.Split(strings.TrimSpace(raw), ".")
	if len(parts) < 2 || len(parts) > 4 {
		return out, fmt.Errorf("invalid version %q", raw)
	}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 || n > 0xffff {
			return out, fmt.Errorf("invalid version %q", raw)
		}
		out[i] = uint16(n)
	}
	return out, nil
}

// drawIcon paints a generic network glyph: a plain blue disc with three connected nodes.
func drawIcon(size int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	c := float64(size)
	center := c / 2
	bg := color.NRGBA{R: 0x2f, G: 0x6b, B: 0xd8, A: 0xff}
	fg := color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	radius := c * 0.46
	thickness := math.Max(c*0.07, 1.2)
	nodeR := math.Max(c*0.085, 1.5)
	nodes := [][2]float64{
		{center, c * 0.28},
		{c * 0.30, c * 0.68},
		{c * 0.70, c * 0.68},
	}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			dx, dy := px-center, py-center
			if dx*dx+dy*dy > radius*radius {
				continue
			}
			paint := fg
			if !onNetwork(px, py, nodes, nodeR, thickness) {
				paint = bg
			}
			img.SetNRGBA(x, y, paint)
		}
	}
	return img
}

func onNetwork(px, py float64, nodes [][2]float64, nodeR, thickness float64) bool {
	for _, n := range nodes {
		if math.Hypot(px-n[0], py-n[1]) <= nodeR {
			return true
		}
	}
	for i := 0; i < len(nodes); i++ {
		for j := i + 1; j < len(nodes); j++ {
			if distToSegment(px, py, nodes[i], nodes[j]) <= thickness/2 {
				return true
			}
		}
	}
	return false
}

func distToSegment(px, py float64, a, b [2]float64) float64 {
	abx, aby := b[0]-a[0], b[1]-a[1]
	apx, apy := px-a[0], py-a[1]
	den := abx*abx + aby*aby
	if den == 0 {
		return math.Hypot(apx, apy)
	}
	t := (apx*abx + apy*aby) / den
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(px-(a[0]+t*abx), py-(a[1]+t*aby))
}

func pngBytes(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// --- VS_VERSIONINFO ---------------------------------------------------------

func utf16z(s string) []byte {
	u := utf16.Encode([]rune(s))
	buf := make([]byte, (len(u)+1)*2)
	for i, v := range u {
		binary.LittleEndian.PutUint16(buf[i*2:], v)
	}
	return buf
}

func align4(buf []byte) []byte {
	for len(buf)%4 != 0 {
		buf = append(buf, 0)
	}
	return buf
}

// verBlock builds one version-info node. value is raw bytes (UTF-16 for text nodes),
// valueLen is wValueLength in bytes for binary values and in WCHARs for text values.
func verBlock(key string, value []byte, valueLen int, text bool, children [][]byte) []byte {
	buf := make([]byte, 6)
	buf = append(buf, utf16z(key)...)
	buf = align4(buf)
	buf = append(buf, value...)
	buf = align4(buf)
	for _, child := range children {
		buf = append(buf, child...)
	}
	buf = align4(buf)
	binary.LittleEndian.PutUint16(buf[0:], uint16(len(buf)))
	binary.LittleEndian.PutUint16(buf[2:], uint16(valueLen))
	if text {
		binary.LittleEndian.PutUint16(buf[4:], 1)
	}
	return buf
}

func verString(key, value string) []byte {
	encoded := utf16z(value)
	return verBlock(key, encoded, len(encoded)/2, true, nil)
}

func fixedFileInfo(v [4]uint16) []byte {
	buf := make([]byte, 52)
	put := func(off int, val uint32) { binary.LittleEndian.PutUint32(buf[off:], val) }
	ms := uint32(v[0])<<16 | uint32(v[1])
	ls := uint32(v[2])<<16 | uint32(v[3])
	put(0, 0xFEEF04BD)
	put(4, 0x00010000)
	put(8, ms)
	put(12, ls)
	put(16, ms)
	put(20, ls)
	put(24, 0x3F)
	put(28, 0)
	put(32, 0x40004) // VOS_NT_WINDOWS32
	put(36, 1)       // VFT_APP
	return buf
}

func versionInfo(ver [4]uint16, fields map[string]string) []byte {
	order := []string{"CompanyName", "FileDescription", "FileVersion", "InternalName", "OriginalFilename", "ProductName", "ProductVersion"}
	var stringsNodes [][]byte
	for _, key := range order {
		if value, ok := fields[key]; ok {
			stringsNodes = append(stringsNodes, verString(key, value))
		}
	}
	table := verBlock("040904b0", nil, 0, true, stringsNodes)
	stringFileInfo := verBlock("StringFileInfo", nil, 0, true, [][]byte{table})
	translation := []byte{0x09, 0x04, 0xB0, 0x04}
	varNode := verBlock("Translation", translation, len(translation), false, nil)
	varFileInfo := verBlock("VarFileInfo", nil, 0, false, [][]byte{varNode})
	return verBlock("VS_VERSION_INFO", fixedFileInfo(ver), 52, false, [][]byte{stringFileInfo, varFileInfo})
}

// --- COFF resource object ---------------------------------------------------

type leaf struct {
	typ  uint16
	id   uint16
	data []byte
}

func coffResource(machine uint16, relocType uint16, icons [][]byte, manifest, verInfo []byte) []byte {
	var leaves []leaf
	for i, icon := range icons {
		leaves = append(leaves, leaf{typ: 3, id: uint16(i + 1), data: icon})
	}
	leaves = append(leaves, leaf{typ: 14, id: 1, data: groupIcon(icons)})
	// Resource directory entries are sorted by type: icons (3), group icon (14), version (16), manifest (24).
	leaves = append(leaves, leaf{typ: 16, id: 1, data: verInfo})
	leaves = append(leaves, leaf{typ: 24, id: 1, data: manifest})

	type group struct {
		typ uint16
		ids []int
	}
	var groups []group
	for i, lf := range leaves {
		if len(groups) == 0 || groups[len(groups)-1].typ != lf.typ {
			groups = append(groups, group{typ: lf.typ})
		}
		groups[len(groups)-1].ids = append(groups[len(groups)-1].ids, i)
	}
	dirSize := 16 + 8*len(groups)
	for _, g := range groups {
		dirSize += 16 + 8*len(g.ids)
		dirSize += len(g.ids) * (16 + 8)
		dirSize += len(g.ids) * 16
	}
	blobAt := (dirSize + 7) &^ 7
	raw := make([]byte, blobAt)
	var relocs [][2]uint32
	cursor := blobAt
	putDir := func(at int, ids int) {
		binary.LittleEndian.PutUint16(raw[at+12:], 0)
		binary.LittleEndian.PutUint16(raw[at+14:], uint16(ids))
	}
	root := 0
	putDir(root, len(groups))
	typeAt := 16 + 8*len(groups)
	for gi, g := range groups {
		ent := root + 16 + 8*gi
		binary.LittleEndian.PutUint32(raw[ent:], uint32(g.typ))
		binary.LittleEndian.PutUint32(raw[ent+4:], uint32(typeAt)|0x80000000)
		putDir(typeAt, len(g.ids))
		nameAt := typeAt + 16 + 8*len(g.ids)
		for ni, idx := range g.ids {
			ent := typeAt + 16 + 8*ni
			binary.LittleEndian.PutUint32(raw[ent:], uint32(leaves[idx].id))
			binary.LittleEndian.PutUint32(raw[ent+4:], uint32(nameAt)|0x80000000)
			putDir(nameAt, 1)
			langAt := nameAt + 16 + 8
			binary.LittleEndian.PutUint32(raw[nameAt+16:], 0x0409)
			binary.LittleEndian.PutUint32(raw[nameAt+20:], uint32(langAt))
			binary.LittleEndian.PutUint32(raw[langAt:], uint32(cursor))
			binary.LittleEndian.PutUint32(raw[langAt+4:], uint32(len(leaves[idx].data)))
			relocs = append(relocs, [2]uint32{uint32(langAt), uint32(cursor)})
			raw = append(raw, leaves[idx].data...)
			for len(raw)%8 != 0 {
				raw = append(raw, 0)
			}
			cursor = len(raw)
			nameAt = langAt + 16
		}
		typeAt = nameAt
	}
	return coffObject(machine, relocType, raw, relocs)
}

func groupIcon(icons [][]byte) []byte {
	buf := make([]byte, 6+14*len(icons))
	binary.LittleEndian.PutUint16(buf[2:], 1)
	binary.LittleEndian.PutUint16(buf[4:], uint16(len(icons)))
	for i, data := range icons {
		ent := buf[6+14*i:]
		w, h := iconDims(data)
		if w >= 256 {
			ent[0], ent[1] = 0, 0
		} else {
			ent[0], ent[1] = byte(w), byte(h)
		}
		binary.LittleEndian.PutUint16(ent[4:], 1)
		binary.LittleEndian.PutUint16(ent[6:], 32)
		binary.LittleEndian.PutUint32(ent[8:], uint32(len(data)))
		binary.LittleEndian.PutUint16(ent[12:], uint16(i+1))
	}
	return buf
}

func iconDims(data []byte) (int, int) {
	if len(data) > 24 && data[0] == 0x89 && string(data[1:4]) == "PNG" {
		return int(binary.BigEndian.Uint32(data[16:])), int(binary.BigEndian.Uint32(data[20:]))
	}
	return int(binary.LittleEndian.Uint32(data[4:])), int(binary.LittleEndian.Uint32(data[8:])) / 2
}

func coffObject(machine, relocType uint16, data []byte, relocs [][2]uint32) []byte {
	const (
		fileHeader    = 20
		sectionHeader = 40
		symSize       = 18
		relocSize     = 10
	)
	rawOff := fileHeader + sectionHeader
	for rawOff%4 != 0 {
		rawOff++
	}
	relocOff := rawOff + len(data)
	symOff := relocOff + len(relocs)*relocSize
	buf := make([]byte, symOff+symSize+4)
	binary.LittleEndian.PutUint16(buf[0:], machine)
	binary.LittleEndian.PutUint16(buf[2:], 1)
	binary.LittleEndian.PutUint32(buf[8:], uint32(symOff))
	binary.LittleEndian.PutUint32(buf[12:], 1)
	copy(buf[fileHeader:fileHeader+8], []byte(".rsrc\x00\x00\x00"))
	binary.LittleEndian.PutUint32(buf[fileHeader+8:], uint32(len(data)))
	binary.LittleEndian.PutUint32(buf[fileHeader+16:], uint32(len(data)))
	binary.LittleEndian.PutUint32(buf[fileHeader+20:], uint32(rawOff))
	binary.LittleEndian.PutUint32(buf[fileHeader+24:], uint32(relocOff))
	binary.LittleEndian.PutUint16(buf[fileHeader+32:], uint16(len(relocs)))
	binary.LittleEndian.PutUint32(buf[fileHeader+36:], 0x40000040)
	copy(buf[rawOff:], data)
	for i, rel := range relocs {
		at := relocOff + i*relocSize
		binary.LittleEndian.PutUint32(buf[at:], rel[0])
		binary.LittleEndian.PutUint32(buf[at+4:], 0)
		binary.LittleEndian.PutUint16(buf[at+8:], relocType)
	}
	copy(buf[symOff:symOff+8], []byte(".rsrc\x00\x00\x00"))
	binary.LittleEndian.PutUint16(buf[symOff+12:], 1)
	buf[symOff+16] = 3
	binary.LittleEndian.PutUint32(buf[symOff+symSize:], 4)
	return buf
}
