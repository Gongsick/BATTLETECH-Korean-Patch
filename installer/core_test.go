package main

import (
	"os"
	"testing"
)

func TestApply(t *testing.T) {
	orig, err := os.ReadFile("testdata/strings_fr-FR.csv")
	if err != nil {
		t.Skip("testdata 없음 — 게임 원본 파일은 저장소에 넣지 않으므로 관리자 PC에서만 돈다")
	}
	gz, _ := os.ReadFile("btk-ko-data.json.gz")
	want, _ := os.ReadFile("testdata/expected.csv")
	d, err := loadPatchData(gz)
	if err != nil {
		t.Fatal(err)
	}
	out, res, err := applyPatch(orig, d)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v out=%s want=%s", res, sha256hex(out)[:16], sha256hex(want)[:16])
	if string(out) != string(want) {
		for i := range out {
			if i >= len(want) || out[i] != want[i] {
				t.Fatalf("diff at %d: %q vs %q", i, out[i:min(i+80, len(out))], want[i:min(i+80, len(want))])
			}
		}
		t.Fatal("len differ")
	}
}
