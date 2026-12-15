package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// 빌드할 때 -ldflags "-X main.repo=소유자/저장소 -X main.appVersion=1.0.0" 으로 넣는다.
var (
	repo       = "OWNER/REPO"
	appVersion = "0.0.0-dev"
)

//go:embed btk-ko-data.json.gz
var embeddedData []byte

const (
	appID      = "637090"
	backupName = "_KoreanPatch_Backup"
	// 한글 폰트 모드는 2022 유저 한글패치(angel606k) 저장소에서 설치할 때 받는다(같은 커밋으로 고정, 해시 확인).
	a606Commit = "6d9d10ef2f6648a7414cd269169fea6e1f8ff084"
	fontZipURL = "https://raw.githubusercontent.com/angel606k/BattleTech-Korean-Localization/" + a606Commit + "/Build/FontReplaceMod_KOR.zip"
	fontZipSHA = "c806c1dfc3b39acacb519b791e1eec351c1dda1cba4c29c7892f285ab3574969"
)

type State struct {
	DataVersion   string   `json:"data_version"`
	OrigSHA       string   `json:"orig_sha256"`
	PatchedSHA    string   `json:"patched_sha256"`
	Subtitles     []string `json:"subtitles"`
	SubCreated    []string `json:"subtitles_created"`
	FontInstalled bool     `json:"font_installed_by_patch"`
	FontDir       string   `json:"font_dir"`
	When          string   `json:"installed_at"`
}

type Manifest struct {
	InstallerVersion string `json:"installer_version"`
	DataVersion      string `json:"data_version"`
	DataURL          string `json:"data_url"`
	DataSHA256       string `json:"data_sha256"`
	ReleaseURL       string `json:"release_url"`
	Notes            string `json:"notes"`
}

var (
	in     = bufio.NewReader(os.Stdin)
	locRel = filepath.Join("BattleTech_Data", "StreamingAssets", "data", "localization", "strings_fr-FR.csv")
	subRel = filepath.Join("BattleTech_Data", "StreamingAssets", "Video", "Subtitles")
)

func say(f string, a ...any) { fmt.Printf(f+"\n", a...) }

func ask(prompt string) string {
	fmt.Print(prompt)
	s, _ := in.ReadString('\n')
	return strings.TrimSpace(s)
}

func pause() { ask("\n엔터를 누르면 창이 닫힙니다.") }

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func main() {
	consoleUTF8()
	defer func() {
		if r := recover(); r != nil {
			say("\n[오류] 예상하지 못한 문제가 생겼습니다: %v", r)
			pause()
		}
	}()
	say("==============================================")
	say(" BATTLETECH 한글패치 설치기 %s", appVersion)
	say("==============================================")

	data, err := loadPatchData(embeddedData)
	if err != nil {
		say("[오류] 내장 번역 데이터를 읽지 못했습니다: %v", err)
		pause()
		return
	}
	man := checkUpdate()
	if man != nil {
		if newer(man.InstallerVersion, appVersion) {
			say("\n* 새 설치기 %s 가 나왔습니다. 받는 곳: %s", man.InstallerVersion, man.ReleaseURL)
		}
		if newer(man.DataVersion, data.Version) {
			say("* 새 번역 데이터 %s 를 받는 중...", man.DataVersion)
			if b, err := download(man.DataURL, man.DataSHA256); err == nil {
				if d2, err := loadPatchData(b); err == nil {
					data = d2
					say("  받았습니다. 번역 데이터 %s 로 설치합니다.", data.Version)
				} else {
					say("  [주의] 새 데이터를 읽지 못해 내장 데이터 %s 를 씁니다: %v", data.Version, err)
				}
			} else {
				say("  [주의] 새 데이터를 받지 못해 내장 데이터 %s 를 씁니다: %v", data.Version, err)
			}
		}
	} else {
		say("\n(업데이트 확인을 건너뜁니다 — 인터넷 연결 또는 GitHub 응답 없음)")
	}

	game := findGame()
	if game == "" {
		say("\n게임 폴더를 자동으로 찾지 못했습니다.")
		for game == "" {
			p := strings.Trim(ask("BATTLETECH 설치 폴더 경로를 붙여 넣고 엔터 (끝내려면 그냥 엔터): "), `"`)
			if p == "" {
				return
			}
			if exists(filepath.Join(p, locRel)) {
				game = p
			} else {
				say("  그 폴더에서 %s 를 찾지 못했습니다.", locRel)
			}
		}
	}
	say("\n게임 폴더: %s", game)
	say("번역 데이터: %s (%s 기준, %d줄)", data.Version, data.Game, len(data.Entries)+len(data.Add))
	say("현재 상태: %s", describe(game))

	for {
		say("\n[1] 한글패치 설치 / 다시 적용 / 업데이트")
		say("[2] 원래대로 되돌리기 (프랑스어 원본 복원)")
		say("[3] 끝내기")
		switch ask("번호를 고르세요: ") {
		case "1":
			if gameRunning() {
				say("\n[멈춤] 게임이 실행 중입니다. 게임을 끈 뒤 다시 고르세요.")
				continue
			}
			install(game, data)
			pause()
			return
		case "2":
			if gameRunning() {
				say("\n[멈춤] 게임이 실행 중입니다. 게임을 끈 뒤 다시 고르세요.")
				continue
			}
			revert(game)
			pause()
			return
		case "3", "":
			return
		}
	}
}

func backupDir(game string) string { return filepath.Join(game, backupName) }

func readState(game string) *State {
	b, err := os.ReadFile(filepath.Join(backupDir(game), "state.json"))
	if err != nil {
		return nil
	}
	var s State
	if json.Unmarshal(b, &s) != nil {
		return nil
	}
	return &s
}

func writeState(game string, s *State) error {
	b, _ := json.MarshalIndent(s, "", "  ")
	return os.WriteFile(filepath.Join(backupDir(game), "state.json"), b, 0644)
}

func describe(game string) string {
	cur, err := os.ReadFile(filepath.Join(game, locRel))
	if err != nil {
		return "언어 파일을 읽지 못함"
	}
	st := readState(game)
	if st != nil && sha256hex(cur) == st.PatchedSHA {
		return "한글패치 " + st.DataVersion + " 적용됨"
	}
	rows, err := parseCSV(cur)
	if err != nil {
		return "언어 파일 형식을 알 수 없음"
	}
	if countHangulRows(rows) < 50 {
		if st != nil {
			return "프랑스어 원본 (Steam 업데이트·무결성 검사로 되돌아간 것으로 보임 — [1]로 다시 적용)"
		}
		return "프랑스어 원본"
	}
	return "다른 한글패치가 적용돼 있음"
}

func writeAtomic(p string, b []byte) error {
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func install(game string, data *PatchData) {
	loc := filepath.Join(game, locRel)
	bdir := backupDir(game)
	if err := os.MkdirAll(bdir, 0755); err != nil {
		say("[오류] 백업 폴더를 만들지 못했습니다: %v", err)
		return
	}
	bak := filepath.Join(bdir, "strings_fr-FR.csv")
	cur, err := os.ReadFile(loc)
	if err != nil {
		say("[오류] 언어 파일을 읽지 못했습니다: %v", err)
		return
	}
	st := readState(game)
	if st == nil {
		st = &State{}
	}
	var orig []byte
	curRows, err := parseCSV(cur)
	if err != nil {
		say("[오류] 언어 파일 형식을 읽지 못했습니다: %v", err)
		return
	}
	switch {
	case countHangulRows(curRows) < 50:
		// 지금 파일이 프랑스어 원본 → 새로 백업
		orig = cur
		if err := os.WriteFile(bak, cur, 0644); err != nil {
			say("[오류] 원본 백업에 실패했습니다: %v", err)
			return
		}
		st.OrigSHA = sha256hex(cur)
		say("\n1) 프랑스어 원본을 백업했습니다 → %s", bak)
	default:
		b, err := os.ReadFile(bak)
		if err != nil {
			say("\n[멈춤] 지금 언어 파일에 이미 다른 한국어가 들어 있고, 이 설치기가 만든 원본 백업이 없습니다.")
			say("Steam 라이브러리 → BATTLETECH 우클릭 → 속성 → 설치된 파일 → '게임 파일 무결성 확인'으로")
			say("프랑스어 원본을 되살린 뒤 설치기를 다시 실행하세요.")
			return
		}
		if st.OrigSHA != "" && sha256hex(b) != st.OrigSHA {
			say("[멈춤] 원본 백업 파일이 기록과 다릅니다. Steam '게임 파일 무결성 확인' 뒤 다시 실행하세요.")
			return
		}
		orig = b
		say("\n1) 백업해 둔 프랑스어 원본을 기준으로 다시 적용합니다.")
	}

	out, res, err := applyPatch(orig, data)
	if err != nil {
		say("[오류] 번역 적용에 실패했습니다: %v", err)
		return
	}
	if err := writeAtomic(loc, out); err != nil {
		say("[오류] 언어 파일을 쓰지 못했습니다(게임이 켜져 있거나 권한 문제): %v", err)
		return
	}
	back, _ := os.ReadFile(loc)
	if sha256hex(back) != sha256hex(out) {
		say("[오류] 쓴 파일을 다시 읽어 보니 내용이 다릅니다. 원본으로 되돌립니다.")
		_ = writeAtomic(loc, orig)
		return
	}
	say("2) 번역 적용: %d줄 교체, %d줄 추가 (원본 %d줄 중)", res.Replaced, res.Added, res.Rows-res.Added)
	if res.Missing > 0 {
		say("   [참고] 게임 버전 차이로 %d줄은 대상 줄이 없어 건너뛰었습니다.", res.Missing)
	}
	st.DataVersion = data.Version
	st.PatchedSHA = sha256hex(out)
	st.When = time.Now().Format("2006-01-02 15:04")

	// 자막
	if subs, err := installSubtitles(game, bdir, st, data.Subtitles); err != nil {
		say("3) [주의] 영상 자막은 설치하지 못했습니다(없어도 게임은 됩니다): %v", err)
	} else {
		st.Subtitles = subs
		say("3) 영상 자막 %d개 설치", len(subs))
	}

	// 폰트 모드
	mods := modsDir()
	fdir := filepath.Join(mods, "FontReplaceMod")
	if exists(filepath.Join(fdir, "FontReplaceMod.dll")) {
		say("4) 한글 폰트 모드가 이미 있습니다 → %s", fdir)
	} else {
		say("4) 한글 폰트 모드(약 26MB)를 받는 중...")
		if err := installFont(mods); err != nil {
			say("   [주의] 폰트 모드를 설치하지 못했습니다: %v", err)
			say("   직접 설치: %s 를 받아 %s 에 압축을 푸세요.", fontZipURL, mods)
		} else {
			st.FontInstalled = true
			st.FontDir = fdir
			say("   설치했습니다 → %s", fdir)
		}
	}
	if err := writeState(game, st); err != nil {
		say("[주의] 설치 기록을 남기지 못했습니다: %v", err)
	}

	say("\n설치가 끝났습니다. 처음 한 번만 게임에서 이렇게 설정하세요.")
	say("  ① 게임 실행 → 메인 메뉴 오른쪽 아래 'MODS' 를 켬(ENABLED) → 게임 재시작")
	say("  ② 설정(Settings) → 언어(Language) → Français 선택")
	say("Steam 업데이트나 '무결성 확인' 뒤에는 프랑스어로 돌아가니, 이 설치기를 다시 실행해 [1]을 고르면 됩니다.")
}

func installSubtitles(game, bdir string, st *State, subs map[string]string) ([]string, error) {
	if len(subs) == 0 {
		return nil, errors.New("데이터에 자막이 없습니다")
	}
	dst := filepath.Join(game, subRel)
	sbak := filepath.Join(bdir, "Subtitles")
	_ = os.MkdirAll(sbak, 0755)
	var done []string
	if !exists(dst) {
		return nil, errors.New("게임 폴더에 자막 폴더가 없습니다")
	}
	for name, text := range subs {
		name = filepath.Base(name)
		if !strings.HasSuffix(name, "-French.srt") {
			continue
		}
		target := filepath.Join(dst, name)
		b := []byte(text)
		if old, err := os.ReadFile(target); err == nil {
			// 이미 우리 자막이면 백업하지 않는다(원본 백업을 덮지 않도록)
			if !bytes.Equal(old, b) && !exists(filepath.Join(sbak, name)) {
				if err := os.WriteFile(filepath.Join(sbak, name), old, 0644); err != nil {
					return done, err
				}
			}
		} else if !contains(st.SubCreated, name) && !exists(filepath.Join(sbak, name)) {
			st.SubCreated = append(st.SubCreated, name)
		}
		if err := os.WriteFile(target, b, 0644); err != nil {
			return done, err
		}
		done = append(done, name)
	}
	if len(done) == 0 {
		return nil, errors.New("받은 묶음에 자막 파일이 없습니다")
	}
	return done, nil
}

func installFont(mods string) error {
	zb, err := download(fontZipURL, fontZipSHA)
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(bytes.NewReader(zb), int64(len(zb)))
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, "FontReplaceMod/") || strings.HasSuffix(f.Name, "/") {
			continue
		}
		rel := filepath.FromSlash(f.Name)
		if strings.Contains(rel, "..") {
			continue
		}
		target := filepath.Join(mods, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		w, err := os.Create(target)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(w, rc)
		rc.Close()
		w.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func revert(game string) {
	bdir := backupDir(game)
	st := readState(game)
	b, err := os.ReadFile(filepath.Join(bdir, "strings_fr-FR.csv"))
	if err != nil {
		say("\n[멈춤] 이 설치기가 만든 원본 백업이 없습니다. Steam '게임 파일 무결성 확인'으로 원본을 되살리세요.")
		return
	}
	if st != nil && st.OrigSHA != "" && sha256hex(b) != st.OrigSHA {
		say("\n[멈춤] 원본 백업이 기록과 다릅니다. Steam '게임 파일 무결성 확인'으로 원본을 되살리세요.")
		return
	}
	if err := writeAtomic(filepath.Join(game, locRel), b); err != nil {
		say("[오류] 원본을 되돌리지 못했습니다: %v", err)
		return
	}
	say("\n1) 언어 파일을 프랑스어 원본으로 되돌렸습니다.")
	n := 0
	sbak := filepath.Join(bdir, "Subtitles")
	if es, err := os.ReadDir(sbak); err == nil {
		for _, e := range es {
			if sb, err := os.ReadFile(filepath.Join(sbak, e.Name())); err == nil {
				if os.WriteFile(filepath.Join(game, subRel, e.Name()), sb, 0644) == nil {
					n++
				}
			}
		}
	}
	if st != nil {
		for _, name := range st.SubCreated {
			if os.Remove(filepath.Join(game, subRel, name)) == nil {
				n++
			}
		}
		st.SubCreated = nil
	}
	say("2) 영상 자막 %d개를 원본으로 되돌렸습니다.", n)
	if st != nil && st.FontInstalled && exists(st.FontDir) {
		if strings.EqualFold(ask("3) 이 설치기가 넣은 한글 폰트 모드도 지울까요? (y/N): "), "y") {
			if err := os.RemoveAll(st.FontDir); err != nil {
				say("   [주의] 지우지 못했습니다: %v", err)
			} else {
				say("   지웠습니다.")
				st.FontInstalled = false
			}
		} else {
			say("   폰트 모드는 그대로 둡니다 → %s", st.FontDir)
		}
	}
	if st != nil {
		st.PatchedSHA = ""
		_ = writeState(game, st)
	}
	say("\n되돌리기가 끝났습니다. 원본 백업은 %s 에 남겨 둡니다.", bdir)
}

// ---------- 게임 폴더 찾기 ----------

var (
	reVdfPath  = regexp.MustCompile(`"path"\s+"([^"]+)"`)
	reInstDir  = regexp.MustCompile(`"installdir"\s+"([^"]+)"`)
	reExtraLib = regexp.MustCompile(`"\d+"\s+"([A-Za-z]:\\\\[^"]+)"`)
)

func findGame() string {
	var roots []string
	for _, s := range steamRoots() {
		roots = append(roots, s)
		vdf, err := os.ReadFile(filepath.Join(s, "steamapps", "libraryfolders.vdf"))
		if err == nil {
			for _, m := range reVdfPath.FindAllStringSubmatch(string(vdf), -1) {
				roots = append(roots, strings.ReplaceAll(m[1], `\\`, `\`))
			}
			for _, m := range reExtraLib.FindAllStringSubmatch(string(vdf), -1) {
				roots = append(roots, strings.ReplaceAll(m[1], `\\`, `\`))
			}
		}
	}
	for _, d := range []string{"C", "D", "E", "F", "G"} {
		roots = append(roots, d+`:\Program Files (x86)\Steam`, d+`:\Steam`, d+`:\SteamLibrary`, d+`:\Program Files\Steam`)
	}
	seen := map[string]bool{}
	for _, r := range roots {
		k := strings.ToLower(filepath.Clean(r))
		if seen[k] {
			continue
		}
		seen[k] = true
		dir := "BATTLETECH"
		if acf, err := os.ReadFile(filepath.Join(r, "steamapps", "appmanifest_"+appID+".acf")); err == nil {
			if m := reInstDir.FindStringSubmatch(string(acf)); m != nil {
				dir = m[1]
			}
		}
		g := filepath.Join(r, "steamapps", "common", dir)
		if exists(filepath.Join(g, locRel)) {
			return g
		}
	}
	return ""
}

func gameRunning() bool {
	out, err := exec.Command("tasklist", "/FI", "IMAGENAME eq BattleTech.exe", "/NH").Output()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(out)), "battletech.exe")
}

// ---------- 네트워크 ----------

var client = &http.Client{Timeout: 120 * time.Second}

func download(url, wantSHA string) ([]byte, error) {
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", "btk-korean-patch-installer/"+appVersion)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if wantSHA != "" && !strings.EqualFold(sha256hex(b), wantSHA) {
		return nil, errors.New("받은 파일의 해시가 맞지 않습니다(손상 또는 변조)")
	}
	return b, nil
}

func checkUpdate() *Manifest {
	if strings.HasPrefix(repo, "OWNER/") {
		return nil
	}
	c := &http.Client{Timeout: 8 * time.Second}
	req, _ := http.NewRequest("GET", "https://github.com/"+repo+"/releases/latest/download/latest.json", nil)
	req.Header.Set("User-Agent", "btk-korean-patch-installer/"+appVersion)
	resp, err := c.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil
	}
	var m Manifest
	if json.NewDecoder(resp.Body).Decode(&m) != nil {
		return nil
	}
	return &m
}

// newer 는 a 가 b 보다 높은 버전(점으로 나눈 숫자)인지 본다.
func newer(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		var x, y int
		if i < len(pa) {
			fmt.Sscanf(pa[i], "%d", &x)
		}
		if i < len(pb) {
			fmt.Sscanf(pb[i], "%d", &y)
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func contains(a []string, s string) bool {
	for _, x := range a {
		if x == s {
			return true
		}
	}
	return false
}
