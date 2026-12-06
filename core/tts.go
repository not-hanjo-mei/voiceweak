package syllafmt

// tts.go — pure-Go end-to-end offline TTS synthesizer.
// Loads a voicebank either from a plaintext .ovpk archive or from voiceweak's
// own installed zero-key .sylapack storage directory, runs the pure-Go MeCab
// UniDic frontend + pe.dnni + lm.dnni (+ charembeds cache) + im.dnni +
// acc2int.dnni + am.dnni + vocoder.dnni (NHV), and writes 48 kHz 16-bit mono WAV.
// Zero dependence on any external binary, zero cgo, cross-platform.

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// LoadedVoice holds a parsed, ready-to-synthesize voicebank.
type LoadedVoice struct {
	Name       string
	SpeakerID  int
	Styles     *Stylebook
	PE         *PhoneEncoder
	LM         *LangModel
	IM         *IntonationModel
	Acc2Int    *Acc2IntModel
	AM         *AcousticModel
	Vocoder    *NHV
	Frontend   *JapaneseFrontend
}

type rawVoiceFiles struct {
	name      string
	spkID     int
	spkVec    []byte // optional 128*f32 (512B): [am.df, am.dt, im, acc2int] for speaker_unified_v2
	stylebook []byte
	pe        []byte
	lm        []byte
	im        []byte
	acc2int   []byte
	am        []byte
	vocoder   []byte
	ceDesc    []byte
	ceKey     []byte
	ceData    []byte
}

func buildLoadedVoice(rf *rawVoiceFiles, fe *JapaneseFrontend) (*LoadedVoice, error) {
	sb, err := ParseStylebook(rf.stylebook)
	if err != nil {
		return nil, fmt.Errorf("stylebook: %w", err)
	}
	pe, err := ParsePhoneEncoder(rf.pe)
	if err != nil {
		return nil, fmt.Errorf("pe.dnni: %w", err)
	}
	lm, err := ParseLangModel(rf.lm)
	if err != nil {
		return nil, fmt.Errorf("lm.dnni: %w", err)
	}
	if len(rf.ceKey) > 0 && len(rf.ceData) > 0 {
		if ce, err := ParseCharEmbedCache(rf.ceDesc, rf.ceKey, rf.ceData); err == nil {
			lm.AttachCache(ce)
		}
	}
	im, err := ParseIntonationModel(rf.im)
	if err != nil {
		return nil, fmt.Errorf("im.dnni: %w", err)
	}
	a2, err := ParseAcc2IntModel(rf.acc2int)
	if err != nil {
		return nil, fmt.Errorf("acc2int.dnni: %w", err)
	}
	am, err := ParseAcousticModel(rf.am)
	if err != nil {
		return nil, fmt.Errorf("am.dnni: %w", err)
	}
	nhv, err := ParseNHV(rf.vocoder)
	if err != nil {
		return nil, fmt.Errorf("vocoder.dnni: %w", err)
	}
	return finalizeLoadedVoice(rf.name, rf.spkID, rf.spkVec, sb, pe, lm, im, a2, am, nhv, fe), nil
}

func finalizeLoadedVoice(name string, spkID int, spkVec []byte, sb *Stylebook, pe *PhoneEncoder, lm *LangModel, im *IntonationModel, a2 *Acc2IntModel, am *AcousticModel, nhv *NHV, fe *JapaneseFrontend) *LoadedVoice {
	if len(spkVec) == 128*4 {
		// speaker_unified_v2 (e.g. Kasane Teto): 4x32 float32 speaker embeddings
		// in exact order [am.df, am.dt, im, acc2int] (verified 0.0 max_abs).
		setCol0 := func(e *Modl4, off int) {
			if e == nil || e.Dim != 32 || e.Vocab < 1 {
				return
			}
			for r := 0; r < 32; r++ {
				e.Data[r*e.Vocab] = math.Float32frombits(binary.LittleEndian.Uint32(spkVec[(off+r)*4:]))
			}
		}
		setCol0(am.DFSpkEmb, 0)
		setCol0(am.DTSpkEmb, 32)
		setCol0(im.SpkEmb, 64)
		setCol0(a2.SpkEmb, 96)
		spkID = 0
	} else if spkID < 0 || spkID >= am.DFSpkEmb.Vocab {
		spkID = 0
	}
	return &LoadedVoice{
		Name:      name,
		SpeakerID: spkID,
		Styles:    sb,
		PE:        pe,
		LM:        lm,
		IM:        im,
		Acc2Int:   a2,
		AM:        am,
		Vocoder:   nhv,
		Frontend:  fe,
	}
}

// LoadVoiceFromOVPK loads a complete voicebank directly from a plaintext .ovpk ZIP.
func LoadVoiceFromOVPK(ovpkPath, dicDir, userDic string) (*LoadedVoice, error) {
	vb, err := OpenVoicebank(ovpkPath)
	if err != nil {
		return nil, err
	}
	defer vb.Close()
	fe, err := LoadJapaneseFrontend(dicDir, userDic)
	if err != nil {
		return nil, err
	}
	vj := vb.JSON
	sbRaw, err := base64.StdEncoding.DecodeString(vj.Entrance.Files["stylebook.dnni"])
	if err != nil || len(sbRaw) == 0 {
		return nil, fmt.Errorf("ovpk %s: missing stylebook.dnni", ovpkPath)
	}
	spkID := 0
	if descB64 := vj.Entrance.Files["desc"]; descB64 != "" {
		if raw, err := base64.StdEncoding.DecodeString(descB64); err == nil && len(raw) >= 2 {
			spkID = int(binary.LittleEndian.Uint16(raw))
		}
	}
	var spkVec []byte
	if svB64 := vj.Entrance.Files["spkvec"]; svB64 != "" {
		spkVec, _ = base64.StdEncoding.DecodeString(svB64)
	}
	netDir := "networks/" + vj.Network + "/"
	voDir, ok := componentDir("vo", vj)
	if !ok {
		return nil, fmt.Errorf("ovpk %s: missing vo component", ovpkPath)
	}
	lmDir, ok := componentDir("lm", vj)
	if !ok {
		return nil, fmt.Errorf("ovpk %s: missing lm component", ovpkPath)
	}
	sb, err := ParseStylebook(sbRaw)
	if err != nil {
		return nil, fmt.Errorf("stylebook: %w", err)
	}
	sbRaw = nil
	peRaw, err := vb.readZip(netDir + "pe.dnni")
	if err != nil {
		return nil, err
	}
	pe, err := ParsePhoneEncoder(peRaw)
	peRaw = nil
	if err != nil {
		return nil, fmt.Errorf("pe.dnni: %w", err)
	}
	lmRaw, err := vb.readZip(lmDir + "/lm.dnni")
	if err != nil {
		return nil, err
	}
	lm, err := ParseLangModel(lmRaw)
	lmRaw = nil
	if err != nil {
		return nil, fmt.Errorf("lm.dnni: %w", err)
	}
	if ceDir, ok := componentDir("charembeds", vj); ok {
		ceDesc, _ := vb.readZip(ceDir + "/desc")
		ceKey, _ := vb.readZip(ceDir + "/key")
		ceData, _ := vb.readZip(ceDir + "/data")
		if len(ceKey) > 0 && len(ceData) > 0 {
			if ce, cerr := ParseCharEmbedCache(ceDesc, ceKey, ceData); cerr == nil {
				lm.AttachCache(ce)
			}
		}
	}
	imRaw, err := vb.readZip(netDir + "im.dnni")
	if err != nil {
		return nil, err
	}
	im, err := ParseIntonationModel(imRaw)
	imRaw = nil
	if err != nil {
		return nil, fmt.Errorf("im.dnni: %w", err)
	}
	a2Raw, err := vb.readZip(netDir + "acc2int.dnni")
	if err != nil {
		return nil, err
	}
	a2, err := ParseAcc2IntModel(a2Raw)
	a2Raw = nil
	if err != nil {
		return nil, fmt.Errorf("acc2int.dnni: %w", err)
	}
	amRaw, err := vb.readZip(netDir + "am.dnni")
	if err != nil {
		return nil, err
	}
	am, err := ParseAcousticModel(amRaw)
	amRaw = nil
	if err != nil {
		return nil, fmt.Errorf("am.dnni: %w", err)
	}
	voRaw, err := vb.readZip(voDir + "/vocoder.dnni")
	if err != nil {
		return nil, err
	}
	nhv, err := ParseNHV(voRaw)
	voRaw = nil
	if err != nil {
		return nil, fmt.Errorf("vocoder.dnni: %w", err)
	}
	return finalizeLoadedVoice(vj.Name, spkID, spkVec, sb, pe, lm, im, a2, am, nhv, fe), nil
}

// readVoiceweakZeroKeyPack reads back a .sylapack file written by voiceweak
// install (NewSylapack uses an all-zero 32-byte stream key; see sylapack.go).
// Official third-party DRM-keyed packs are intentionally rejected so voiceweak
// never extracts or uses DRM wrapping keys to decrypt external packs.
func readVoiceweakZeroKeyPack(path string) (map[string][]byte, []string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	if len(data) < 0x170 || string(data[0:8]) != magic {
		return nil, nil, fmt.Errorf("sylapack %s: invalid header", path)
	}
	ver := binary.LittleEndian.Uint32(data[8:12])
	if ver != 2 {
		return nil, nil, fmt.Errorf("sylapack %s: unsupported version %d", path, ver)
	}
	packID := binary.LittleEndian.Uint64(data[12:20])
	packVer := binary.LittleEndian.Uint32(data[20:24])
	var idb [8]byte
	binary.LittleEndian.PutUint64(idb[:], packID)
	base := uint64(binary.LittleEndian.Uint32(idb[0:4]))
	nonce := make([]byte, 8)
	copy(nonce, idb[4:])
	binary.LittleEndian.PutUint32(nonce[4:], packVer)
	zeroKey := make([]byte, 32)
	decAt := func(off, n int) ([]byte, error) {
		if off < 0 || n < 0 || off+n > len(data) {
			return nil, fmt.Errorf("sylapack %s: out-of-range slice [%#x:+%#x]", path, off, n)
		}
		ks := Keystream(zeroKey, base, nonce, off, n)
		out := make([]byte, n)
		for i := 0; i < n; i++ {
			out[i] = data[off+i] ^ ks[i]
		}
		return out, nil
	}
	fields, err := decAt(0x120, 0x20)
	if err != nil {
		return nil, nil, err
	}
	tableAOff := int(binary.LittleEndian.Uint32(fields[0x08:]))
	entriesOff := int(binary.LittleEndian.Uint32(fields[0x10:]))
	nTableA := int(binary.LittleEndian.Uint32(fields[0x14:]) >> 16)
	nEntries := int(binary.LittleEndian.Uint32(fields[0x18:]) >> 16)
	payloadOff := int(binary.LittleEndian.Uint32(fields[0x1c:]))
	if payloadOff != 0x170 || nTableA > 256 || nEntries > 4096 || entriesOff < payloadOff || entriesOff >= len(data) {
		return nil, nil, fmt.Errorf("sylapack %s: not a voiceweak zero-key pack (load from .ovpk instead)", path)
	}
	var tableA []string
	if nTableA > 0 {
		trec, err := decAt(tableAOff, 6*nTableA)
		if err != nil {
			return nil, nil, err
		}
		for i := 0; i < nTableA; i++ {
			so := int(binary.LittleEndian.Uint32(trec[4*i:]))
			sl := int(binary.LittleEndian.Uint16(trec[4*nTableA+2*i:]))
			sb, err := decAt(so, sl)
			if err != nil {
				return nil, nil, err
			}
			tableA = append(tableA, string(sb))
		}
	}
	entries := make(map[string][]byte, nEntries)
	erecs, err := decAt(entriesOff, 0x10*nEntries)
	if err != nil {
		return nil, nil, err
	}
	for i := 0; i < nEntries; i++ {
		r := erecs[0x10*i:]
		no := int(binary.LittleEndian.Uint32(r[0:]))
		nl := int(binary.LittleEndian.Uint16(r[4:]))
		do := int(binary.LittleEndian.Uint32(r[8:]))
		dl := int(binary.LittleEndian.Uint32(r[12:]))
		nb, err := decAt(no, nl)
		if err != nil {
			return nil, nil, err
		}
		db, err := decAt(do, dl)
		if err != nil {
			return nil, nil, err
		}
		entries[string(nb)] = db
	}
	return entries, tableA, nil
}

// foldAliasKey lowercases s and removes ASCII spaces, hyphens, and underscores
// so alias queries like "kasaneteto" or "kasane-teto" match "Kasane Teto"
// dynamically without hardcoding per-voicebank alias tables.
func foldAliasKey(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if r == ' ' || r == '-' || r == '_' || r == '\t' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// loadLangDisplayAliases loads optional narrator display aliases strictly from
// <dicDir>/lang_en.txt or <storageDir>/../resources/lang_en.txt. It returns:
//   - lookup: normalized alias -> canonical narrator name
//   - revDisplay: canonical narrator name -> original-cased display aliases
func loadLangDisplayAliases(storageDir, dicDir string) (map[string]string, map[string][]string) {
	lookup := map[string]string{}
	revDisplay := map[string][]string{}
	var cands []string
	if dicDir != "" {
		cands = append(cands, filepath.Join(expandHome(dicDir), "lang_en.txt"))
	}
	if storageDir != "" {
		cands = append(cands, filepath.Join(filepath.Dir(expandHome(storageDir)), "resources", "lang_en.txt"))
	}
	for _, p := range cands {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			eq := strings.IndexByte(line, '=')
			if eq < 0 || !strings.HasPrefix(line, "\"") {
				continue
			}
			lhs := strings.Trim(strings.TrimSpace(line[:eq]), "\"")
			rhs := strings.Trim(strings.TrimSpace(line[eq+1:]), "\"")
			lhs = strings.TrimPrefix(lhs, "sn_")
			if lhs == "" || rhs == "" {
				continue
			}
			low := strings.ToLower(rhs)
			if _, exists := lookup[low]; !exists {
				lookup[low] = lhs
			}
			if folded := foldAliasKey(rhs); folded != "" && folded != low {
				if _, exists := lookup[folded]; !exists {
					lookup[folded] = lhs
				}
			}
			dup := false
			for _, ex := range revDisplay[lhs] {
				if strings.EqualFold(ex, rhs) {
					dup = true
					break
				}
			}
			if !dup {
				revDisplay[lhs] = append(revDisplay[lhs], rhs)
			}
		}
	}
	return lookup, revDisplay
}

func loadLangAliases(storageDir, dicDir string) map[string]string {
	lookup, _ := loadLangDisplayAliases(storageDir, dicDir)
	return lookup
}

func normalizeNarratorQuery(query string, aliases map[string]string) string {
	q := strings.TrimSpace(query)
	if q == "" {
		return ""
	}
	if mapped, ok := aliases[strings.ToLower(q)]; ok {
		return mapped
	}
	if mapped, ok := aliases[foldAliasKey(q)]; ok {
		return mapped
	}
	return q
}

// findOVPK looks for a matching .ovpk archive in explicit path, voicesDir,
// $VOICEWEAK_VOICES, standalone default voices dir, exe/cwd, or legacy parent.
func findOVPK(voicesDir, storageDir, targetName string) string {
	expTarget := expandHome(targetName)
	if strings.HasSuffix(strings.ToLower(expTarget), ".ovpk") {
		if pathExists(expTarget) {
			return expTarget
		}
	}
	_, dataDir, _ := defaultDirs()
	var dirs []string
	if voicesDir != "" {
		dirs = append(dirs, expandHome(voicesDir))
	}
	if env := strings.TrimSpace(os.Getenv("VOICEWEAK_VOICES")); env != "" {
		dirs = append(dirs, expandHome(env))
	}
	dirs = append(dirs, filepath.Join(dataDir, "voices"))
	if res := strings.TrimSpace(os.Getenv("MYGO_RESOURCES")); res != "" {
		dirs = append(dirs, filepath.Join(res, "voices"), res)
	}
	if exe, err := os.Executable(); err == nil {
		ed := filepath.Dir(exe)
		dirs = append(dirs, filepath.Join(ed, "voices"), ed)
	}
	dirs = append(dirs, "voices", ".")
	if storageDir != "" {
		sd := expandHome(storageDir)
		vp := filepath.Dir(filepath.Dir(sd))
		dirs = append(dirs, sd, vp, filepath.Dir(vp))
	}
	dirs = append(dirs, "..")
	seen := map[string]bool{}
	var absDirs []string
	for _, d := range dirs {
		abs, err := filepath.Abs(d)
		if err != nil || seen[abs] {
			continue
		}
		seen[abs] = true
		absDirs = append(absDirs, abs)
		if targetName != "" {
			cand := filepath.Join(abs, targetName+".ovpk")
			if pathExists(cand) {
				return cand
			}
		}
		ents, err := os.ReadDir(abs)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".ovpk") {
				continue
			}
			base := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			if targetName == "" || strings.EqualFold(base, targetName) {
				return filepath.Join(abs, e.Name())
			}
		}
	}
	// Second pass: inspect embedded JSON voice name and entrance speaker slug
	// so renamed files or ASCII speaker IDs (e.g. "028-jashinchan" -> "jashinchan")
	// resolve cleanly without hardcoded alias tables.
	if targetName != "" {
		targetFold := foldAliasKey(targetName)
		for _, abs := range absDirs {
			ents, err := os.ReadDir(abs)
			if err != nil {
				continue
			}
			for _, e := range ents {
				if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".ovpk") {
					continue
				}
				full := filepath.Join(abs, e.Name())
				info, err := inspectOVPKInfo(full)
				if err != nil {
					continue
				}
				if strings.EqualFold(info.Name, targetName) || (targetFold != "" && foldAliasKey(info.Name) == targetFold) {
					return full
				}
				for _, al := range info.Aliases {
					if strings.EqualFold(al, targetName) || (targetFold != "" && foldAliasKey(al) == targetFold) {
						return full
					}
				}
			}
		}
	}
	return ""
}

func loadVoiceFromStoragePacks(storageDir, targetName, dicDir, userDic string) (*LoadedVoice, error) {
	ents, err := os.ReadDir(storageDir)
	if err != nil {
		return nil, err
	}
	var idcPath string
	var matchedName string
	for _, e := range ents {
		if !strings.HasSuffix(e.Name(), ".idc") {
			continue
		}
		nm := strings.TrimSuffix(e.Name(), ".idc")
		if targetName == "" || strings.EqualFold(nm, targetName) {
			idcPath = filepath.Join(storageDir, e.Name())
			matchedName = nm
			break
		}
	}
	if idcPath == "" {
		return nil, fmt.Errorf("narrator %q not found in %s", targetName, storageDir)
	}
	rawIDC, err := os.ReadFile(idcPath)
	if err != nil {
		return nil, err
	}
	var idc struct {
		NarratorID string   `json:"narrator_id"`
		Entrance   string   `json:"entrance_component"`
		CompList   []string `json:"comp_list"`
	}
	if err := json.Unmarshal(rawIDC, &idc); err != nil {
		return nil, err
	}
	if idc.NarratorID != "" {
		matchedName = idc.NarratorID
	}
	entMap, tableA, err := readVoiceweakZeroKeyPack(filepath.Join(storageDir, idc.Entrance+".sylapack"))
	if err != nil {
		return nil, err
	}
	rf := &rawVoiceFiles{
		name:      matchedName,
		spkVec:    entMap["spkvec"],
		stylebook: entMap["stylebook.dnni"],
	}
	if desc := entMap["desc"]; len(desc) >= 2 {
		rf.spkID = int(binary.LittleEndian.Uint16(desc))
	}
	// Resolve component packs via TableA names (sha256(packName).sylapack) and idc.CompList.
	var compHashes []string
	for _, dep := range tableA {
		if dep != "" {
			compHashes = append(compHashes, FileName(dep))
		}
	}
	compHashes = append(compHashes, idc.CompList...)
	seen := map[string]bool{}
	for _, h := range compHashes {
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		pp := filepath.Join(storageDir, h+".sylapack")
		m, _, err := readVoiceweakZeroKeyPack(pp)
		if err != nil {
			continue
		}
		if b := m["pe.dnni"]; len(b) > 0 {
			rf.pe = b
		}
		if b := m["im.dnni"]; len(b) > 0 {
			rf.im = b
		}
		if b := m["acc2int.dnni"]; len(b) > 0 {
			rf.acc2int = b
		}
		if b := m["am.dnni"]; len(b) > 0 {
			rf.am = b
		}
		if b := m["lm.dnni"]; len(b) > 0 {
			rf.lm = b
		}
		if b := m["vocoder.dnni"]; len(b) > 0 {
			rf.vocoder = b
		}
		if k, d := m["key"], m["data"]; len(k) > 0 && len(d) > 0 {
			rf.ceDesc = m["desc"]
			rf.ceKey = k
			rf.ceData = d
		}
	}
	if len(rf.stylebook) == 0 || len(rf.pe) == 0 || len(rf.im) == 0 || len(rf.acc2int) == 0 ||
		len(rf.am) == 0 || len(rf.lm) == 0 || len(rf.vocoder) == 0 {
		return nil, fmt.Errorf("storage %s: incomplete voice components for %q", storageDir, matchedName)
	}
	fe, err := LoadJapaneseFrontend(dicDir, userDic)
	if err != nil {
		return nil, err
	}
	return buildLoadedVoice(rf, fe)
}

var (
	voiceCacheMu sync.Mutex
	voiceCache   = map[string]*LoadedVoice{}

	userDictCacheMu sync.Mutex
	userDictCache   = map[string]cachedUserDict{}
)

// ClearVoiceCache drops all cached LoadedVoice instances and closes their
// underlying file handles where applicable (e.g. after deleting a voicebank or
// dictionary).
func ClearVoiceCache() {
	voiceCacheMu.Lock()
	clear(voiceCache)
	voiceCacheMu.Unlock()
}

type cachedUserDict struct {
	modUnix int64
	size    int64
	ud      *UserDict
}

func loadUserDictCached(path string) (*UserDict, error) {
	p := expandHome(strings.TrimSpace(path))
	if p == "" {
		return ParseUserDictCSV(""), nil
	}
	fi, err := os.Stat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return ParseUserDictCSV(""), nil
		}
		return nil, err
	}
	userDictCacheMu.Lock()
	if c, ok := userDictCache[p]; ok && c.modUnix == fi.ModTime().UnixNano() && c.size == fi.Size() {
		userDictCacheMu.Unlock()
		return c.ud, nil
	}
	userDictCacheMu.Unlock()

	ud, err := LoadUserDictCSV(p)
	if err != nil {
		return nil, err
	}
	userDictCacheMu.Lock()
	userDictCache[p] = cachedUserDict{modUnix: fi.ModTime().UnixNano(), size: fi.Size(), ud: ud}
	userDictCacheMu.Unlock()
	return ud, nil
}

// LoadVoiceWithOptions resolves narrator (Japanese ID, English alias, or .ovpk
// path) using standalone SynthOptions. Direct plaintext .ovpk archives are
// preferred over legacy .sylapack storage because .ovpk weights are stored
// uncompressed (ZIP STORE) and need no stream decryption or duplicate copies.
func LoadVoiceWithOptions(opts SynthOptions, narrator string) (*LoadedVoice, error) {
	dicDir, binUserDic, ok := LocateDicDirWithConfig(opts.DicDir, opts.StorageDir)
	if !ok {
		return nil, fmt.Errorf("MeCab dictionary directory not found (run `voiceweak install-dic <dir>` or set VOICEWEAK_DIC)")
	}
	aliases := loadLangAliases(opts.StorageDir, dicDir)
	target := normalizeNarratorQuery(narrator, aliases)
	key := opts.VoicesDir + "|" + dicDir + "|" + opts.StorageDir + "|" + target
	voiceCacheMu.Lock()
	if v, ok := voiceCache[key]; ok {
		voiceCacheMu.Unlock()
		return v, nil
	}
	// On mobile keep at most one loaded voicebank in RAM (~100-200 MB each) so
	// switching voices doesn't trigger Android's low-memory killer.
	evicted := false
	if (runtime.GOOS == "android" || runtime.GOOS == "ios") && len(voiceCache) > 0 {
		clear(voiceCache)
		evicted = true
	}
	voiceCacheMu.Unlock()
	if evicted {
		runtime.GC()
		debug.FreeOSMemory()
	}

	var lv *LoadedVoice
	var err error
	if strings.HasSuffix(strings.ToLower(strings.TrimSpace(narrator)), ".ovpk") {
		lv, err = LoadVoiceFromOVPK(expandHome(strings.TrimSpace(narrator)), dicDir, binUserDic)
	} else {
		if ovpk := findOVPK(opts.VoicesDir, opts.StorageDir, target); ovpk != "" {
			lv, err = LoadVoiceFromOVPK(ovpk, dicDir, binUserDic)
		}
		if lv == nil && opts.StorageDir != "" {
			lv2, err2 := loadVoiceFromStoragePacks(expandHome(opts.StorageDir), target, dicDir, binUserDic)
			if err2 == nil {
				lv, err = lv2, nil
			} else if err == nil {
				err = err2
			}
		}
		if lv == nil && err == nil {
			err = fmt.Errorf("narrator %q not found (run `voiceweak voicebanks` or `voiceweak install <file.ovpk>`)", narrator)
		}
	}
	if err != nil {
		return nil, err
	}
	voiceCacheMu.Lock()
	voiceCache[key] = lv
	voiceCacheMu.Unlock()
	return lv, nil
}

// LoadVoice resolves narrator (Japanese ID, English alias, or .ovpk path),
// preferring plaintext .ovpk archives and falling back to zero-key storageDir.
func LoadVoice(storageDir, narrator string) (*LoadedVoice, error) {
	return LoadVoiceWithOptions(SynthOptions{StorageDir: storageDir}, narrator)
}

// BlendStyle parses an emotion expression (e.g. "", "happy", "happy=50",
// "angry=80,sad=60") and applies each emotion's weighted offset relative to the
// base style (normal/neutral) without normalizing when weights exceed 100:
//
//	out = base + sum((entry_i - base) * (w_i / 100))
func (s *Stylebook) BlendStyle(expr string) (StyleEntry, error) {
	if len(s.Entries) == 0 {
		return StyleEntry{}, fmt.Errorf("stylebook is empty")
	}
	base := s.Entries[0]
	for _, e := range s.Entries {
		if e.Name == "normal" || e.Name == "neutral" {
			base = e
			break
		}
	}
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return base, nil
	}
	type term struct {
		e StyleEntry
		w float64
	}
	var terms []term
	for _, part := range strings.Split(expr, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		nm := part
		w := 100.0
		if eq := strings.IndexByte(part, '='); eq >= 0 {
			nm = strings.TrimSpace(part[:eq])
			v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(part[eq+1:]), "%")), 64)
			if err != nil {
				return StyleEntry{}, fmt.Errorf("invalid emotion weight in %q: %w", part, err)
			}
			if v < 0 {
				v = 0
			} else if v > 100 {
				v = 100
			}
			w = v
		}
		found := s.resolveStyleEntry(nm)
		if found == nil {
			names := make([]string, len(s.Entries))
			for i, e := range s.Entries {
				names[i] = e.Name
			}
			return StyleEntry{}, fmt.Errorf("unknown emotion %q (available: %s)", nm, strings.Join(names, ", "))
		}
		if w > 0 {
			terms = append(terms, term{e: *found, w: w})
		}
	}
	if len(terms) == 0 {
		return base, nil
	}
	out := base
	out.Name = expr
	for _, t := range terms {
		af := float32(t.w / 100.0)
		for i := 0; i < 32; i++ {
			out.Vec32[i] += (t.e.Vec32[i] - base.Vec32[i]) * af
		}
		for i := 0; i < 5; i++ {
			out.BapOffset[i] += (t.e.BapOffset[i] - base.BapOffset[i]) * af
		}
		out.GainDB += (t.e.GainDB - base.GainDB) * af
		out.PitchLogitOffset += (t.e.PitchLogitOffset - base.PitchLogitOffset) * af
		out.OverallSpeed += (t.e.OverallSpeed - base.OverallSpeed) * af
	}
	if base.OverallSpeed > 0.01 && out.OverallSpeed < 0.25 {
		out.OverallSpeed = 0.25
	}
	return out, nil
}

// Synthesize converts Japanese text into 48 kHz float32 PCM samples using strict
// MeCab frontend defaults (deterministic reference parity).
// speed is 50..200 (100 = normal); pitch is -300..300 cents (0 = normal).
func (lv *LoadedVoice) Synthesize(text, emotionExpr string, speed, pitch int) ([]float32, int, error) {
	return lv.synthesizeCore(text, emotionExpr, speed, pitch, nil, SynthOptions{})
}

// SynthesizeWithOptions converts text into 48 kHz float32 PCM samples applying
// custom user_dict.csv, English->katakana, inline [emotion/speed/pitch/pause]
// tags, and optional --zh-approx Mandarin approximation.
func (lv *LoadedVoice) SynthesizeWithOptions(text, emotionExpr string, speed, pitch int, opts SynthOptions) ([]float32, int, error) {
	ud, err := loadUserDictCached(opts.UserDic)
	if err != nil {
		return nil, 0, fmt.Errorf("user_dict %s: %w", opts.UserDic, err)
	}
	return lv.synthesizeCore(text, emotionExpr, speed, pitch, ud, opts)
}

func (lv *LoadedVoice) synthesizeCore(text, emotionExpr string, speed, pitch int, ud *UserDict, opts SynthOptions) ([]float32, int, error) {
	if speed <= 0 {
		speed = 100
	}
	if speed < 50 {
		speed = 50
	} else if speed > 200 {
		speed = 200
	}
	if pitch < -300 {
		pitch = -300
	} else if pitch > 300 {
		pitch = 300
	}
	st, err := lv.Styles.BlendStyle(emotionExpr)
	if err != nil {
		return nil, 0, err
	}
	if opts.InlineTags {
		base := tagState{style: st, speed: speed, pitch: pitch}
		if spans, hasTags := parseInlineTags(text, lv.Styles, base); hasTags {
			return lv.synthesizeTagged(spans, base, ud, opts)
		}
	}
	u, err := lv.Frontend.AnalyzeWithOptions(text, lv.PE, ud, opts)
	if err != nil {
		return nil, 0, err
	}
	lmOut := lv.LM.Forward(u.Tokens)
	predAcc, imPitch, durFrames, _ := lv.IM.Predict(u.Phones, lmOut, lv.LM.OutDim, u.WordIdx, lv.SpeakerID, st.Vec32)

	// Start target accents from im.dnni's LM-conditioned prediction; apply any
	// explicit user-dictionary L/H overrides via acc2int residual logit shift.
	targetAcc := make([]int, len(predAcc))
	copy(targetAcc, predAcc)
	hasOverride := false
	for i := range targetAcc {
		if u.ExplicitAcc[i] && u.DictAcc[i] != predAcc[i] {
			targetAcc[i] = u.DictAcc[i]
			hasOverride = true
		}
	}
	var pBase, pUser []float32
	if hasOverride {
		pBase = lv.Acc2Int.Predict(u.Phones, predAcc, lv.SpeakerID, st.Vec32)
		pUser = lv.Acc2Int.Predict(u.Phones, targetAcc, lv.SpeakerID, st.Vec32)
	}
	finalPitch := ApplyPitchResidual(imPitch, pBase, pUser, st.PitchLogitOffset)

	// Apply leading silence clamp (10 frames = 50 ms) and speed scaling (non-silence phones).
	spd := float64(speed) / 100.0
	if st.OverallSpeed > 0.01 {
		spd *= float64(st.OverallSpeed)
	}
	silID, _, _ := lv.PE.EncodeJaPhone("sil")
	pauID, _, _ := lv.PE.EncodeJaPhone("pau")
	for i := range u.Phones {
		d := durFrames[i]
		if i == 0 && u.Phones[i].PhoneID == silID {
			d = 10
		} else if spd != 1.0 && u.Phones[i].PhoneID != silID && u.Phones[i].PhoneID != pauID {
			d = int(math.Round(float64(d) / spd))
			if d < 1 {
				d = 1
			}
		}
		u.Phones[i].DurFrames = d
		u.Phones[i].Pitch = finalPitch[i]
		// Update Aux22 accent one-hot for _ttsdt0 to reflect final targetAcc.
		if u.Phones[i].HasPitch {
			u.Phones[i].Aux22[18] = 0
			u.Phones[i].Aux22[19] = 0
			u.Phones[i].Aux22[20] = 0
			if targetAcc[i] == 1 || targetAcc[i] == 2 {
				u.Phones[i].Aux22[18+targetAcc[i]] = 1.0
			} else {
				u.Phones[i].Aux22[18] = 1.0
			}
		}
	}

	pitchScale := float32(math.Pow(2.0, float64(pitch)/1200.0))
	voc72, _, T := lv.AM.PredictWithBap(u.Phones, lv.SpeakerID, st.Vec32, st.BapOffset, pitchScale)
	mix, _, _ := lv.Vocoder.Synthesize(voc72, T)
	gain := math.Pow(10.0, float64(st.GainDB)/20.0)
	for i, s := range mix {
		v := float64(s) * gain
		if v > 1.0 {
			v = 1.0
		} else if v < -1.0 {
			v = -1.0
		}
		mix[i] = float32(v)
	}
	return mix, lv.Vocoder.SampleRate, nil
}

// buildNormalizedSpanMap replicates AnalyzeWithOptions's inline ruby, user_dict
// matching, and digit-to-kanji substitution on raw, returning the normalized
// surface text and per-byte span index into chunkSpans.
func buildNormalizedSpanMap(raw string, rawSpan []int, ud *UserDict) (string, []int) {
	return buildNormalizedSpanMapMode(raw, rawSpan, ud, false)
}

func buildNormalizedSpanMapMode(raw string, rawSpan []int, ud *UserDict, zhApprox bool) (string, []int) {
	var out strings.Builder
	out.Grow(len(raw))
	outSpan := make([]int, 0, len(raw))
	emit := func(s string, sp int) {
		out.WriteString(s)
		for i := 0; i < len(s); i++ {
			outSpan = append(outSpan, sp)
		}
	}
	normSeg := func(seg string, segSpan []int) {
		rs := []rune(seg)
		rOff := make([]int, len(rs))
		off := 0
		for i, r := range rs {
			rOff[i] = off
			off += utf8.RuneLen(r)
		}
		for i := 0; i < len(rs); {
			sp := segSpan[rOff[i]]
			if d0, ok := isASCIIDigitRune(rs[i]); ok {
				intPart := []byte{d0}
				j := i + 1
				for j < len(rs) {
					if dj, ok := isASCIIDigitRune(rs[j]); ok {
						intPart = append(intPart, dj)
						j++
						continue
					}
					if (rs[j] == ',' || rs[j] == '，') && j+3 < len(rs) {
						_, ok1 := isASCIIDigitRune(rs[j+1])
						_, ok2 := isASCIIDigitRune(rs[j+2])
						_, ok3 := isASCIIDigitRune(rs[j+3])
						if ok1 && ok2 && ok3 {
							j++
							continue
						}
					}
					break
				}
				emit(intToKanjiMode(string(intPart), zhApprox), sp)
				if j+1 < len(rs) && (rs[j] == '.' || rs[j] == '．') {
					if _, ok := isASCIIDigitRune(rs[j+1]); ok {
						emit("点", segSpan[rOff[j]])
						j++
						kdig := []string{"ゼロ", "一", "二", "三", "四", "五", "六", "七", "八", "九"}
						if zhApprox {
							kdig[0] = "零"
						}
						for j < len(rs) {
							if dj, ok := isASCIIDigitRune(rs[j]); ok {
								emit(kdig[dj-'0'], segSpan[rOff[j]])
								j++
							} else {
								break
							}
						}
					}
				}
				i = j
				continue
			}
			emit(string(rs[i]), sp)
			i++
		}
	}
	hasRubyOrEsc := strings.ContainsAny(raw, "{}\\")
	if hasRubyOrEsc || (ud != nil && len(ud.Entries) > 0) {
		segStart := 0
		for pos := 0; pos < len(raw); {
			if hasRubyOrEsc && raw[pos] == '\\' && pos+1 < len(raw) && (raw[pos+1] == '{' || raw[pos+1] == '}') {
				if pos > segStart {
					normSeg(raw[segStart:pos], rawSpan[segStart:pos])
				}
				emit(raw[pos+1:pos+2], rawSpan[pos+1])
				pos += 2
				segStart = pos
				continue
			}
			if hasRubyOrEsc && raw[pos] == '{' {
				if m, mlen, ok := matchInlineRuby(raw, pos); ok {
					if pos > segStart {
						normSeg(raw[segStart:pos], rawSpan[segStart:pos])
					}
					emit(m.Surface, rawSpan[pos])
					pos += mlen
					segStart = pos
					continue
				}
			}
			if _, mlen, ok := ud.matchAtMode(raw, pos, zhApprox); ok {
				if pos > segStart {
					normSeg(raw[segStart:pos], rawSpan[segStart:pos])
				}
				out.WriteString(raw[pos : pos+mlen])
				outSpan = append(outSpan, rawSpan[pos:pos+mlen]...)
				pos += mlen
				segStart = pos
				continue
			}
			_, sz := utf8.DecodeRuneInString(raw[pos:])
			if sz <= 0 {
				sz = 1
			}
			pos += sz
		}
		if segStart < len(raw) {
			normSeg(raw[segStart:], rawSpan[segStart:])
		}
	} else {
		normSeg(raw, rawSpan)
	}
	return out.String(), outSpan
}

// trimSpaceWithSpans trims leading/trailing Unicode whitespace while keeping
// the parallel per-byte span index slice aligned.
func trimSpaceWithSpans(s string, sp []int) (string, []int) {
	start := 0
	for start < len(s) {
		r, sz := utf8.DecodeRuneInString(s[start:])
		if !unicode.IsSpace(r) {
			break
		}
		start += sz
	}
	end := len(s)
	for end > start {
		r, sz := utf8.DecodeLastRuneInString(s[start:end])
		if !unicode.IsSpace(r) {
			break
		}
		end -= sz
	}
	return s[start:end], sp[start:end]
}

// synthesizeTagged executes single-pass multi-emotion synthesis across parsed
// inline textSpan items: MeCab/UniDic runs on full pause-delimited sentences,
// lm.dnni sees the entire utterance, im.dnni/acc2int/am.df receive per-phone
// style vectors, and am.dt + vocoder gain use raised-cosine smoothed per-frame
// trajectories across mid-speech style boundaries (without bleeding over pauses).
func (lv *LoadedVoice) synthesizeTagged(spans []textSpan, base tagState, ud *UserDict, opts SynthOptions) ([]float32, int, error) {
	type chunkItem struct {
		pauseMs int
		state   tagState
		spans   []textSpan
	}
	var items []chunkItem
	for _, sp := range spans {
		if sp.pauseMs > 0 {
			if len(items) > 0 && items[len(items)-1].pauseMs > 0 {
				items[len(items)-1].pauseMs += sp.pauseMs
			} else {
				items = append(items, chunkItem{pauseMs: sp.pauseMs, state: sp.state})
			}
			continue
		}
		if sp.text == "" {
			continue
		}
		if len(items) > 0 && items[len(items)-1].pauseMs == 0 {
			items[len(items)-1].spans = append(items[len(items)-1].spans, sp)
		} else {
			items = append(items, chunkItem{spans: []textSpan{sp}})
		}
	}

	silID, _, _ := lv.PE.EncodeJaPhone("sil")
	pauID, _, _ := lv.PE.EncodeJaPhone("pau")
	silPhone, err := lv.PE.BuildJaPhone("sil", "補助記号", 0, true)
	if err != nil {
		return nil, 0, err
	}

	allTokens := []LMToken{{Special: LMTokStart}}
	allPhones := []PhoneFeat{silPhone}
	allWordIdx := []int{0}
	allDictAcc := []int{0}
	allExplicit := []bool{false}
	allStates := []tagState{base}
	extraPauseFrames := []int{0}
	fixedPauseFrames := []int{0}

	hasSpeech := false
	firstSpeechState := base
	lastSpeechState := base
	hasFirstSpeech := false
	var lastAnalyzeErr error

	for _, it := range items {
		if it.pauseMs > 0 {
			frames := int(math.Round(float64(it.pauseMs) / 5.0))
			if frames < 1 {
				frames = 1
			}
			lastIdx := len(allPhones) - 1
			if lastIdx > 0 && allPhones[lastIdx].PhoneID == pauID {
				// Extend immediately preceding punctuation pause instead of inserting
				// a synthetic extra LM token that would alter sentence context.
				if fixedPauseFrames[lastIdx] > 0 {
					fixedPauseFrames[lastIdx] += frames
				} else {
					extraPauseFrames[lastIdx] += frames
				}
			} else {
				pf, err := lv.PE.BuildJaPhone("pau", "補助記号", 0, true)
				if err != nil {
					return nil, 0, err
				}
				wi := len(allTokens)
				allTokens = append(allTokens, LMToken{Word: "、", Special: LMTokWord})
				allPhones = append(allPhones, pf)
				allWordIdx = append(allWordIdx, wi)
				allDictAcc = append(allDictAcc, 0)
				allExplicit = append(allExplicit, false)
				allStates = append(allStates, it.state)
				extraPauseFrames = append(extraPauseFrames, 0)
				fixedPauseFrames = append(fixedPauseFrames, frames)
			}
			continue
		}

		var rawBuf strings.Builder
		var rawSpan []int
		for si, sp := range it.spans {
			rawBuf.WriteString(sp.text)
			for b := 0; b < len(sp.text); b++ {
				rawSpan = append(rawSpan, si)
			}
		}
		raw, rawSpan := trimSpaceWithSpans(rawBuf.String(), rawSpan)
		if raw == "" {
			continue
		}
		u, err := lv.Frontend.AnalyzeWithOptions(raw, lv.PE, ud, opts)
		if err != nil {
			lastAnalyzeErr = err
			continue
		}
		normText, normSpan := buildNormalizedSpanMapMode(raw, rawSpan, ud, opts.ZhApprox)

		// Map inner tokens [1 .. len(u.Tokens)-2] back to byte ranges in normText.
		nInnerTok := len(u.Tokens) - 2
		if nInnerTok <= 0 || len(u.Phones) <= 2 {
			continue
		}
		tokBase := len(allTokens) - 1
		tokRange := make([][2]int, len(u.Tokens))
		cursor := 0
		lastSp := rawSpan[0]
		for wi := 1; wi < len(u.Tokens)-1; wi++ {
			tok := u.Tokens[wi]
			allTokens = append(allTokens, tok)
			if tok.Word != "" && cursor < len(normText) {
				if idx := strings.Index(normText[cursor:], tok.Word); idx >= 0 {
					stOff := cursor + idx
					enOff := stOff + len(tok.Word)
					tokRange[wi] = [2]int{stOff, enOff}
					cursor = enOff
					lastSp = normSpan[stOff]
					continue
				}
			}
			tokRange[wi] = [2]int{-1, lastSp}
		}

		// Append inner phones [1 .. len(u.Phones)-2], assigning per-phone state
		// (proportionally across runes if a single morpheme crosses a tag boundary).
		innerPhones := len(u.Phones) - 1
		for pi := 1; pi < innerPhones; {
			wi := u.WordIdx[pi]
			pj := pi + 1
			for pj < innerPhones && u.WordIdx[pj] == wi {
				pj++
			}
			count := pj - pi
			rg := tokRange[wi]
			var rStates []int
			if rg[0] >= 0 && rg[1] > rg[0] && rg[1] <= len(normSpan) {
				s0 := normSpan[rg[0]]
				uniform := true
				for b := rg[0] + 1; b < rg[1]; b++ {
					if normSpan[b] != s0 {
						uniform = false
						break
					}
				}
				if !uniform {
					for b := rg[0]; b < rg[1]; {
						rStates = append(rStates, normSpan[b])
						_, sz := utf8.DecodeRuneInString(normText[b:rg[1]])
						if sz <= 0 {
							sz = 1
						}
						b += sz
					}
				}
			}
			for k := 0; k < count; k++ {
				idx := pi + k
				spIdx := 0
				if len(rStates) > 0 {
					spIdx = rStates[(k*len(rStates))/count]
				} else if rg[0] >= 0 && rg[0] < len(normSpan) {
					spIdx = normSpan[rg[0]]
				} else {
					spIdx = rg[1]
				}
				if spIdx < 0 || spIdx >= len(it.spans) {
					spIdx = 0
				}
				st := it.spans[spIdx].state
				ph := u.Phones[idx]
				allPhones = append(allPhones, ph)
				allWordIdx = append(allWordIdx, wi+tokBase)
				allDictAcc = append(allDictAcc, u.DictAcc[idx])
				allExplicit = append(allExplicit, u.ExplicitAcc[idx])
				allStates = append(allStates, st)
				extraPauseFrames = append(extraPauseFrames, 0)
				fixedPauseFrames = append(fixedPauseFrames, 0)
				if ph.PhoneID != silID && ph.PhoneID != pauID {
					hasSpeech = true
					if !hasFirstSpeech {
						firstSpeechState = st
						hasFirstSpeech = true
					}
					lastSpeechState = st
				}
			}
			pi = pj
		}
	}

	if !hasSpeech && len(allPhones) <= 1 {
		if lastAnalyzeErr != nil {
			return nil, 0, lastAnalyzeErr
		}
		return nil, 0, fmt.Errorf("frontend: no pronounceable tokens")
	}

	// Leading & trailing sil adopt neighboring speech styles.
	allStates[0] = firstSpeechState
	endTokIdx := len(allTokens)
	allTokens = append(allTokens, LMToken{Special: LMTokEnd})
	allPhones = append(allPhones, silPhone)
	allWordIdx = append(allWordIdx, endTokIdx)
	allDictAcc = append(allDictAcc, 0)
	allExplicit = append(allExplicit, false)
	allStates = append(allStates, lastSpeechState)
	extraPauseFrames = append(extraPauseFrames, 0)
	fixedPauseFrames = append(fixedPauseFrames, 0)

	P := len(allPhones)
	phoneStyles := make([][32]float32, P)
	logitOffsets := make([]float32, P)
	for i := 0; i < P; i++ {
		phoneStyles[i] = allStates[i].style.Vec32
		logitOffsets[i] = allStates[i].style.PitchLogitOffset
	}

	lmOut := lv.LM.Forward(allTokens)
	predAcc, imPitch, durFrames, _ := lv.IM.PredictPerPhone(
		allPhones, lmOut, lv.LM.OutDim, allWordIdx, lv.SpeakerID, firstSpeechState.style.Vec32, phoneStyles,
	)

	targetAcc := make([]int, len(predAcc))
	copy(targetAcc, predAcc)
	hasOverride := false
	for i := range targetAcc {
		if allExplicit[i] && allDictAcc[i] != predAcc[i] {
			targetAcc[i] = allDictAcc[i]
			hasOverride = true
		}
	}
	var pBase, pUser []float32
	if hasOverride {
		pBase = lv.Acc2Int.PredictPerPhone(allPhones, predAcc, lv.SpeakerID, firstSpeechState.style.Vec32, phoneStyles)
		pUser = lv.Acc2Int.PredictPerPhone(allPhones, targetAcc, lv.SpeakerID, firstSpeechState.style.Vec32, phoneStyles)
	}
	finalPitch := ApplyPitchResidualPerPhone(imPitch, pBase, pUser, logitOffsets)

	totalFrames := 0
	phoneStartFrame := make([]int, P)
	insertPauseFrames := make([]int, P)
	for i := range allPhones {
		phoneStartFrame[i] = totalFrames
		d := durFrames[i]
		if i == 0 && allPhones[i].PhoneID == silID {
			d = 10
		} else if fixedPauseFrames[i] > 0 {
			// Keep a short natural pau (<=60ms) in am.dnni for clean release/onset
			// coarticulation, then splice exact digital silence for the remainder so
			// long [pause=...] tags neither stretch breath noise nor waste vocoder time.
			const maxNaturalFixedPau = 12
			if fixedPauseFrames[i] > maxNaturalFixedPau {
				d = maxNaturalFixedPau
				insertPauseFrames[i] = fixedPauseFrames[i] - maxNaturalFixedPau
			} else {
				d = fixedPauseFrames[i]
			}
		} else if extraPauseFrames[i] > 0 {
			// Preserve am.dnni's natural punctuation pause duration and splice the
			// requested extra silence at the quietest point of the pau segment.
			insertPauseFrames[i] = extraPauseFrames[i]
		} else if allPhones[i].PhoneID != silID && allPhones[i].PhoneID != pauID {
			st := allStates[i]
			spd := float64(st.speed) / 100.0
			if st.style.OverallSpeed > 0.01 {
				spd *= float64(st.style.OverallSpeed)
			}
			if spd != 1.0 {
				d = int(math.Round(float64(d) / spd))
			}
		}
		if d < 1 {
			d = 1
		}
		allPhones[i].DurFrames = d
		allPhones[i].Pitch = finalPitch[i]
		totalFrames += d
		if allPhones[i].HasPitch {
			allPhones[i].Aux22[18] = 0
			allPhones[i].Aux22[19] = 0
			allPhones[i].Aux22[20] = 0
			if targetAcc[i] == 1 || targetAcc[i] == 2 {
				allPhones[i].Aux22[18+targetAcc[i]] = 1.0
			} else {
				allPhones[i].Aux22[18] = 1.0
			}
		}
	}

	frameStyles := make([][32]float32, totalFrames)
	frameBap := make([][5]float32, totalFrames)
	framePitchScale := make([]float32, totalFrames)
	frameGainLin := make([]float32, totalFrames)
	isSil := make([]bool, totalFrames)
	fi := 0
	for i, ph := range allPhones {
		st := allStates[i]
		ps := float32(math.Pow(2.0, float64(st.pitch)/1200.0))
		gl := float32(math.Pow(10.0, float64(st.style.GainDB)/20.0))
		sil := ph.PhoneID == silID || ph.PhoneID == pauID
		for k := 0; k < ph.DurFrames; k++ {
			frameStyles[fi] = st.style.Vec32
			frameBap[fi] = st.style.BapOffset
			framePitchScale[fi] = ps
			frameGainLin[fi] = gl
			isSil[fi] = sil
			fi++
		}
	}
	// Smooth ~60 ms raised-cosine ramp across mid-speech style boundaries;
	// strictly stops at sil/pau boundaries so adjacent phrases stay crisp.
	smoothFrameStyles(frameStyles, frameBap, framePitchScale, frameGainLin, isSil, 6)

	voc72, _, T := lv.AM.PredictPerFrame(allPhones, lv.SpeakerID, phoneStyles, frameStyles, frameBap, framePitchScale)
	mix, _, _ := lv.Vocoder.Synthesize(voc72, T)

	hop := 240
	if T > 0 && len(mix) >= T {
		hop = len(mix) / T
	}
	if hop < 1 {
		hop = 1
	}
	for i, s := range mix {
		t := i / hop
		if t >= T {
			t = T - 1
		}
		g := float64(frameGainLin[t])
		if t+1 < T {
			gNext := float64(frameGainLin[t+1])
			if gNext != g {
				frac := float64(i-t*hop) / float64(hop)
				g += (gNext - g) * frac
			}
		}
		v := float64(s) * g
		if v > 1.0 {
			v = 1.0
		} else if v < -1.0 {
			v = -1.0
		}
		mix[i] = float32(v)
	}

	// Splice exact digital silence for explicit [pause=...] tags at the quietest
	// point inside each marked pau phone, with short 2 ms raised-cosine fades.
	extraTotal := 0
	for _, nf := range insertPauseFrames {
		extraTotal += nf * hop
	}
	if extraTotal > 0 {
		out := make([]float32, 0, len(mix)+extraTotal)
		prev := 0
		fadeLen := lv.Vocoder.SampleRate / 500 // 2 ms (96 samples @ 48 kHz)
		if fadeLen < 16 {
			fadeLen = 16
		}
		for i, nf := range insertPauseFrames {
			if nf <= 0 {
				continue
			}
			pStart := phoneStartFrame[i] * hop
			pEnd := (phoneStartFrame[i] + allPhones[i].DurFrames) * hop
			if pStart < prev {
				pStart = prev
			}
			if pEnd > len(mix) {
				pEnd = len(mix)
			}
			cut := findQuietestCut(mix, pStart, pEnd, hop)
			out = append(out, mix[prev:cut]...)
			// Gentle fade-out on the last fadeLen samples before digital silence.
			fl := fadeLen
			if fl > cut-prev {
				fl = cut - prev
			}
			for k := 0; k < fl; k++ {
				w := float32(0.5 * (1.0 + math.Cos(math.Pi*float64(k+1)/float64(fl+1))))
				out[len(out)-fl+k] *= w
			}
			// Exact silence block.
			out = append(out, make([]float32, nf*hop)...)
			// Copy post-cut fade-in region in the next slice.
			prev = cut
			flIn := fadeLen
			if flIn > len(mix)-prev {
				flIn = len(mix) - prev
			}
			for k := 0; k < flIn; k++ {
				w := float32(0.5 * (1.0 - math.Cos(math.Pi*float64(k+1)/float64(flIn+1))))
				mix[prev+k] *= w
			}
		}
		out = append(out, mix[prev:]...)
		mix = out
	}
	return mix, lv.Vocoder.SampleRate, nil
}

// findQuietestCut returns the sample offset inside [start, end] (biased within
// the interior when wide enough) whose short window has the minimum energy.
func findQuietestCut(mix []float32, start, end, win int) int {
	if end <= start {
		return start
	}
	span := end - start
	lo := start + span/10
	hi := end - span/10
	if hi <= lo {
		return start + span/2
	}
	if win < 16 {
		win = 16
	}
	if win >= hi-lo {
		return (lo + hi) / 2
	}
	bestPos := (lo + hi) / 2
	bestEnergy := math.Inf(1)
	step := win / 4
	if step < 1 {
		step = 1
	}
	for p := lo; p+win <= hi; p += step {
		var e float64
		for k := 0; k < win; k++ {
			v := float64(mix[p+k])
			e += v * v
		}
		if e < bestEnergy {
			bestEnergy = e
			bestPos = p + win/2
		}
	}
	return bestPos
}

// SayWithOptions synthesizes text with full standalone options and selectable
// audio format (wav, flac, pcm in pure Go; mp3, opus, ogg, aac via ffmpeg).
// Pass out == "-" to write encoded audio bytes directly to stdout.
func SayWithOptions(opts SynthOptions, narrator, text, emotion, out, format string, speed, pitch int) error {
	fmtName := format
	if strings.TrimSpace(fmtName) == "" {
		fmtName = FormatFromPath(out)
	}
	fmtName, err := NormalizeAudioFormat(fmtName)
	if err != nil {
		return err
	}
	lv, err := LoadVoiceWithOptions(opts, narrator)
	if err != nil {
		return err
	}
	pcm, sr, err := lv.SynthesizeWithOptions(text, emotion, speed, pitch, opts)
	if err != nil {
		return err
	}
	encoded, _, err := EncodeAudio(pcm, sr, fmtName)
	if err != nil {
		return err
	}
	if out == "-" {
		_, err = os.Stdout.Write(encoded)
		return err
	}
	if dir := filepath.Dir(out); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(out, encoded, 0o644)
}

// SayGo synthesizes text directly to out (48 kHz 16-bit mono WAV, or inferred
// format from out's extension) using strict defaults for backward compatibility.
func SayGo(storageDir, narrator, text, emotion, out string, speed, pitch int) error {
	lv, err := LoadVoice(storageDir, narrator)
	if err != nil {
		return err
	}
	pcm, sr, err := lv.Synthesize(text, emotion, speed, pitch)
	if err != nil {
		return err
	}
	fmtName := FormatFromPath(out)
	encoded, _, err := EncodeAudio(pcm, sr, fmtName)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(out); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(out, encoded, 0o644)
}
