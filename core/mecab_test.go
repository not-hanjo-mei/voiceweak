package syllafmt

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenDic(t *testing.T) {
	dicDir, _, ok := LocateDicDir("")
	if !ok {
		t.Skip("MeCab dictionary not present")
	}
	for _, c := range []struct {
		path  string
		typ   uint32
		lex   uint32
		feat0 string
	}{
		{filepath.Join(dicDir, "sys.dic"), 0, 879403, "補助記号,句点"},
		{filepath.Join(dicDir, "unk.dic"), 2, 35, "名詞,普通名詞"},
	} {
		data, err := os.ReadFile(c.path)
		if err != nil {
			t.Skipf("dic missing: %v", err)
		}
		d, err := OpenDic(data)
		if err != nil {
			t.Fatalf("%s: %v", c.path, err)
		}
		if d.Type != c.typ || d.LexSize != c.lex {
			t.Fatalf("%s: type=%d lex=%d", c.path, d.Type, d.LexSize)
		}
		f := d.Feature(d.Tokens[0])
		if len(f) < len(c.feat0) || f[:len(c.feat0)] != c.feat0 {
			t.Fatalf("%s: feature0=%q", c.path, f)
		}
		t.Logf("%s OK charset=%s feature0=%q", c.path, d.Charset, f)
	}
}

func TestOpenSVDMat(t *testing.T) {
	dicDir, _, ok := LocateDicDir("")
	if !ok {
		t.Skip("MeCab dictionary not present")
	}
	u, err := os.ReadFile(filepath.Join(dicDir, "matrix.bin.400.usi"))
	if err != nil {
		t.Skip("matrix missing")
	}
	m, err := OpenSVDMat(u)
	if err != nil {
		t.Fatal(err)
	}
	if m.Dim != 15388 || m.Rank != 400 {
		t.Fatalf("usi dim=%d rank=%d", m.Dim, m.Rank)
	}
	v, err := os.ReadFile(filepath.Join(dicDir, "matrix.bin.400.vhti"))
	if err != nil {
		t.Skip("matrix missing")
	}
	m2, err := OpenSVDMat(v)
	if err != nil {
		t.Fatal(err)
	}
	if m2.Dim != 15626 || m2.Rank != 400 {
		t.Fatalf("vhti dim=%d rank=%d", m2.Dim, m2.Rank)
	}
	t.Logf("usi 15 388×400, vhti 15 626×400 parsed")
}

func TestFeatureFields(t *testing.T) {
	f := "名詞,普通名詞,アウトカム,3,C1,,71369858138382848"
	fs := FeatureFields(f)
	if len(fs) != 7 || fs[0] != "名詞" || fs[2] != "アウトカム" {
		t.Fatalf("fields=%q", fs)
	}
	if Pron(f) != "アウトカム" {
		t.Fatalf("pron=%q", Pron(f))
	}
}

func TestDAWalkRootTransfers(t *testing.T) {
	dicDir, _, ok := LocateDicDir("")
	if !ok {
		t.Skip("MeCab dictionary not present")
	}
	data, err := os.ReadFile(filepath.Join(dicDir, "unk.dic"))
	if err != nil {
		t.Skip("unk.dic missing")
	}
	d, err := OpenDic(data)
	if err != nil {
		t.Fatal(err)
	}
	if d.U(0) != 1 {
		t.Fatalf("root unit = %#x, want 1", d.U(0))
	}
	// first-byte transfer table (verified live):
	for c, wantU := range map[byte]uint32{0xE3: 0x32, 0xE4: 0x2a, 0xE9: 0x76} {
		n, ok := d.DAWalk(0, c)
		if !ok {
			t.Fatalf("walk %#x failed", c)
		}
		if d.U(n) != wantU {
			t.Errorf("walk %#x → node %d U=%#x, want %#x", c, n, d.U(n), wantU)
		}
	}
}
