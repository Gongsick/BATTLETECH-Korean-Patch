package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
)

// PatchData 는 배포 데이터(btk-ko-data.json.gz)의 구조다.
// entries 의 키는 원본 키 문자열의 sha256 앞 16자리(16진수)다.
// 원본 게임 텍스트를 담지 않고, 사용자 PC의 원본 파일에 번역을 입힌다.
type PatchData struct {
	Format  int               `json:"format"`
	Version string            `json:"version"`
	Game    string            `json:"game"`
	Hash    string            `json:"hash"`
	Entries map[string]string `json:"entries"`
	Add     [][2]string       `json:"add"`
	// 영상 자막(파일 이름 → 내용). 2022 유저 한글패치(angel606k, MIT) 자막을 용어집에 맞춰 고친 것.
	Subtitles map[string]string `json:"subtitles"`
}

func loadPatchData(gz []byte) (*PatchData, error) {
	r, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var d PatchData
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, err
	}
	if d.Format != 1 || len(d.Entries) == 0 {
		return nil, errors.New("데이터 형식이 맞지 않습니다")
	}
	return &d, nil
}

func keyHash(k string) string {
	s := sha256.Sum256([]byte(k))
	return hex.EncodeToString(s[:])[:16]
}

func sha256hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// parseCSV 는 파이썬 csv 모듈(기본 방언)과 같은 규칙으로 읽는다.
func parseCSV(b []byte) ([][]string, error) {
	var rows [][]string
	var row []string
	var f strings.Builder
	i, n := 0, len(b)
	inField := false
	endRow := func() {
		row = append(row, f.String())
		f.Reset()
		rows = append(rows, row)
		row = nil
		inField = false
	}
	for i < n {
		c := b[i]
		if !inField && c == '"' {
			// 따옴표 필드
			i++
			for {
				if i >= n {
					return nil, errors.New("따옴표가 닫히지 않았습니다")
				}
				if b[i] == '"' {
					if i+1 < n && b[i+1] == '"' {
						f.WriteByte('"')
						i += 2
						continue
					}
					i++
					break
				}
				f.WriteByte(b[i])
				i++
			}
			inField = true
			continue
		}
		switch c {
		case ',':
			row = append(row, f.String())
			f.Reset()
			inField = false
			i++
		case '\r':
			if i+1 < n && b[i+1] == '\n' {
				i++
			}
			i++
			endRow()
		case '\n':
			i++
			endRow()
		default:
			f.WriteByte(c)
			inField = true
			i++
		}
	}
	if inField || len(row) > 0 {
		endRow()
	}
	return rows, nil
}

// writeCSV 는 파이썬 csv.writer(QUOTE_MINIMAL, 줄끝 \r\n)와 같은 바이트를 만든다.
func writeCSV(rows [][]string) []byte {
	var buf bytes.Buffer
	for _, r := range rows {
		for j, v := range r {
			if j > 0 {
				buf.WriteByte(',')
			}
			if strings.ContainsAny(v, ",\"\r\n") || (len(r) == 1 && v == "") {
				buf.WriteByte('"')
				buf.WriteString(strings.ReplaceAll(v, `"`, `""`))
				buf.WriteByte('"')
			} else {
				buf.WriteString(v)
			}
		}
		buf.WriteString("\r\n")
	}
	return buf.Bytes()
}

func hasHangul(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Hangul, r) {
			return true
		}
	}
	return false
}

// countHangulRows 는 한국어가 들어간 줄 수를 센다(원본인지 판정용).
func countHangulRows(rows [][]string) int {
	n := 0
	for _, r := range rows {
		if len(r) > 1 && hasHangul(r[1]) {
			n++
		}
	}
	return n
}

type ApplyResult struct {
	Rows, Replaced, Added, Missing int
}

// applyPatch 는 원본 프랑스어 파일 바이트에 번역을 입혀 새 파일 바이트를 돌려준다.
func applyPatch(orig []byte, d *PatchData) ([]byte, ApplyResult, error) {
	var res ApplyResult
	rows, err := parseCSV(orig)
	if err != nil {
		return nil, res, err
	}
	if len(rows) < 2 || len(rows[0]) < 2 || rows[0][0] != "KEY" {
		return nil, res, errors.New("언어 파일 머리글이 예상과 다릅니다")
	}
	seen := map[string]bool{}
	used := map[string]bool{}
	for _, r := range rows[1:] {
		if len(r) < 2 {
			continue
		}
		seen[r[0]] = true
		h := keyHash(r[0])
		if v, ok := d.Entries[h]; ok {
			r[1] = v
			used[h] = true
			res.Replaced++
		}
	}
	for _, a := range d.Add {
		if !seen[a[0]] {
			rows = append(rows, []string{a[0], a[1]})
			res.Added++
		}
	}
	res.Missing = len(d.Entries) - len(used)
	res.Rows = len(rows) - 1
	return writeCSV(rows), res, nil
}

func fmtSize(n int64) string {
	return fmt.Sprintf("%.1f MB", float64(n)/1024/1024)
}
