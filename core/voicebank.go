package syllafmt

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Voicebank models an uncompressed voicebank ZIP archive.
type Voicebank struct {
	JSON   VoiceJSON
	Path   string // ovpk file path
	zipr   *zip.ReadCloser
	Camera // no-op marker to keep struct shape stable for future fields
}

type Camera struct{}

// VoiceJSON is voices/<name>.json inside the ovpk.
type VoiceJSON struct {
	Format     int               `json:"format"`
	Name       string            `json:"name"`
	Network    string            `json:"network"`
	Components map[string]string `json:"components"`
	PackNames  struct {
		Entrance    string `json:"entrance"`
		Tts         string `json:"tts"`
		Vo          string `json:"vo"`
		Lm          string `json:"lm"`
		Charembeds  string `json:"charembeds"`
	} `json:"pack_names"`
	Languages []string `json:"languages"`
	Hex       string   `json:"hex"`
	Entrance  struct {
		Files  map[string]string          `json:"files"`  // base64
		Assets map[string]string          `json:"assets"` // virtual path -> assets/<sha>.jpg
	} `json:"entrance"`
}

// OpenVoicebank opens a .ovpk (plain ZIP) and parses its voice JSON.
func OpenVoicebank(path string) (*Voicebank, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("open ovpk: %w", err)
	}
	var vj VoiceJSON
	found := false
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "voices/") && strings.HasSuffix(f.Name, ".json") {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			data, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				return nil, err
			}
			if err := json.Unmarshal(data, &vj); err != nil {
				return nil, fmt.Errorf("parse %s: %w", f.Name, err)
			}
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("ovpk %s: no voices/*.json", path)
	}
	return &Voicebank{JSON: vj, Path: path, zipr: zr, Camera: Camera{}}, nil
}

// Close releases the zip handle.
func (v *Voicebank) Close() error { return v.zipr.Close() }

// readZip extracts one member.
func (v *Voicebank) readZip(name string) ([]byte, error) {
	for _, f := range v.zipr.File {
		if f.Name == name {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			if f.UncompressedSize64 > 0 && f.UncompressedSize64 <= 1<<30 {
				buf := make([]byte, f.UncompressedSize64)
				if _, err := io.ReadFull(rc, buf); err != nil {
					return nil, err
				}
				return buf, nil
			}
			return io.ReadAll(rc)
		}
	}
	return nil, fmt.Errorf("ovpk: member %q not found", name)
}

// has reports zip membership.
func (v *Voicebank) has(prefix, rest string) ([]byte, bool) {
	data, err := v.readZip(prefix + rest)
	return data, err == nil
}

// dirFiles lists zip members under dir (file part only, sorted).
func (v *Voicebank) dirFiles(dir string) []string {
	var out []string
	for _, f := range v.zipr.File {
		if strings.HasPrefix(f.Name, dir+"/") {
			out = append(out, strings.TrimPrefix(f.Name, dir+"/"))
		}
	}
	return out
}

func (v *Voicebank) buildEntrancePack() *Sylapack {
	pk := NewSylapack(uint64(hashn(v.JSON.PackNames.Entrance)), 103, v.JSON.PackNames.Entrance)
	for name, b64data := range v.JSON.Entrance.Files {
		raw, _ := base64.StdEncoding.DecodeString(b64data)
		pk.Add(name, raw)
	}
	for vpath, asset := range v.JSON.Entrance.Assets {
		if data, ok := v.has("assets/", asset); ok {
			pk.Add(vpath, data)
			if trimmed := strings.TrimPrefix(vpath, "pub/"); trimmed != vpath {
				pk.Add(trimmed, data)
			}
		}
	}
	// Entrance tableA carries the REAL pack names of the dependency
	// components (vo/lm/charembeds/tts): create_instance pre-loads them,
	// registers each as a module under its pack name, and the ms_model
	// ctor later searches the module registry by the manifest's lm_name
	// (= the real lm pack name; runtime-verified "no dep_lm" when tableA
	// is hashed). tableB MUST stay empty: both tables are iterated, so
	// duplicated entries re-register every module → "duplicate component
	// name" (elf 0xa3ef4b).
	pn := v.JSON.PackNames
	pk.TableA = []string{
		pn.Vo,
		pn.Lm,
		pn.Charembeds,
		pn.Tts,
	}
	pk.TableB = nil
	return pk
}

// compList returns the idc's comp_list (dependency component hashes).
func (v *Voicebank) compList() []string {
	raw, _ := base64.StdEncoding.DecodeString(v.JSON.Entrance.Files["pub/rc/idc.json"])
	var idc struct {
		CompList []string `json:"comp_list"`
	}
	if json.Unmarshal(raw, &idc) != nil {
		return nil
	}
	return idc.CompList
}

func (v *Voicebank) packID(name string) uint64 { return hashn(name) }

// hashn is a deterministic (FNV-1a based) stand-in for Python's hash(),
// only used for pack_id — the value just needs to be stable per name.
func hashn(s string) uint64 {
	var h uint64 = 0xcbf29ce484222325
	for _, b := range []byte(s) {
		h ^= uint64(b)
		h *= 0x100000001b3
	}
	return h & 0xffffffffffff
}

// Install writes the full storage layout for the engine:
// 5 sylapacks (sha256-named), one .idc, one .ppkg.
func (v *Voicebank) Install(storageDir string) error {
	if err := os.MkdirAll(storageDir, 0o755); err != nil {
		return err
	}
	vj := v.JSON

	// entrance
	ent := v.buildEntrancePack()
	entPath := filepath.Join(storageDir, FileName(vj.PackNames.Entrance)+".sylapack")
	if err := writeFile(entPath, ent.Build()); err != nil {
		return err
	}

	// tts + components
	type pcap struct {
		packName string
		dir      string
	}
	for _, p := range []pcap{
		{vj.PackNames.Tts, "networks/" + vj.Network},
		{vj.PackNames.Vo, "components/vo/" + vj.Components["Vo" /*canonical below*/]},
	} {
		_ = p
	}
	// canonical component dirs (keys as seen in the ovpk):
	packs := []pcap{
		{vj.PackNames.Tts, "networks/" + vj.Network},
	}
	if c, ok := componentDir("vo", vj); ok {
		packs = append(packs, pcap{vj.PackNames.Vo, c})
	}
	if c, ok := componentDir2("lm", vj); ok {
		packs = append(packs, pcap{vj.PackNames.Lm, c})
	}
	if c, ok := componentDir2("charembeds", vj); ok {
		packs = append(packs, pcap{vj.PackNames.Charembeds, c})
	}
	for _, p := range packs {
		pk := NewSylapack(v.packID(p.packName), 103, p.packName)
		for _, fn := range v.dirFiles(p.dir) {
			data, _ := v.readZip(p.dir + "/" + fn)
			pk.Add(fn, data)
		}
		// The tts (ms_model) pack's tables carry its dependency pack
		// names: the ms_model ctor resolves "{}/lm/Bob"-style deps by
		// matching candidates against the loaded sylapacks' registered
		// tables (first-session decompile: FUN_00b44050 dep loop;
		// runtime-verified "dep list not complete" when empty).
		if p.packName == vj.PackNames.Tts {
			for _, dep := range []string{
				vj.PackNames.Lm,
				vj.PackNames.Vo,
				vj.PackNames.Charembeds,
			} {
				pk.TableA = append(pk.TableA, dep)
				pk.TableB = append(pk.TableB, dep)
			}
		}
		built := pk.Build()
		basename := FileName(p.packName)
		path := filepath.Join(storageDir, basename+".sylapack")
		if err := writeFile(path, built); err != nil {
			return err
		}
		// Also write a hash-named companion pack for comp_list lookups.
		alias := NewSylapack(uint64(hashn(basename)), 103, basename)
		for _, fn := range v.dirFiles(p.dir) {
			data, _ := v.readZip(p.dir + "/" + fn)
			alias.Add(fn, data)
		}
		if err := writeFile(filepath.Join(storageDir, sha256Hex(basename)+".sylapack"), alias.Build()); err != nil {
			return err
		}
	}

	// idc: embedded pub/rc/idc.json + entrance_component
	idcB64 := vj.Entrance.Files["pub/rc/idc.json"]
	if idcB64 == "" {
		return fmt.Errorf("ovpk: no embedded pub/rc/idc.json")
	}
	idcRaw, _ := base64.StdEncoding.DecodeString(idcB64)
	var idc map[string]any
	if err := json.Unmarshal(idcRaw, &idc); err != nil {
		return fmt.Errorf("parse idc: %w", err)
	}
	idc["entrance_component"] = FileName(vj.PackNames.Entrance)
	idcBytes, err := json.Marshal(idc)
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(storageDir, vj.Name+".idc"), idcBytes); err != nil {
		return err
	}

	// ppkg
	ppkg, _ := json.Marshal(map[string]any{
		"prod_id":       "voiceweak-" + vj.Name,
		"prod_name":     "voiceweak " + vj.Name,
		"vendor_name":   "voiceweak",
		"ndc_name":      vj.Name,
		"narrator_list": []string{vj.Name},
	})
	return writeFile(filepath.Join(storageDir, "voiceweak-"+vj.Name+".ppkg"), ppkg)
}

func componentDir(key string, vj VoiceJSON) (string, bool) {
	h := vj.Components[key]
	if h == "" {
		h = vj.Components[upper(key)]
	}
	if h == "" {
		return "", false
	}
	return keyPrefix(key) + "/" + h, true
}

func componentDir2(key string, vj VoiceJSON) (string, bool) {
	return componentDir(key, vj)
}

func upper(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// sha256Hex returns the hex sha256 of s.
func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
func keyPrefix(k string) string {
	switch k {
	case "vo":
		return "components/vo"
	case "lm":
		return "components/lm"
	case "charembeds":
		return "components/charembeds"
	}
	return k
}

func writeFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0o644)
}

// ensure interface use (Go vet cleanliness).
var _ = bytes.Equal
