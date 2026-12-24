package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// ---------- 自动识别 Nexus ID ----------
//
// 已有 mod 没有安装记录，只能靠两条线索：
//  1. mod 目录里的小文本文件经常带 nexus 链接（README、说明、ini 等）——最可靠
//  2. 用目录名去 Nexus 搜索，规范化后名字完全对得上才认

var nexusURLRe = regexp.MustCompile(`(?i)nexusmods\.com/([a-z0-9\-]+)/mods/(\d+)`)

var textExts = map[string]bool{
	".txt": true, ".md": true, ".json": true, ".ini": true, ".cfg": true,
	".xml": true, ".nfo": true, ".log": true, ".url": true, ".yml": true, ".yaml": true,
}

const maxSniffSize = 512 * 1024

type detectHit struct {
	ModID  int
	Domain string
	File   string
}

// sniffNexusID 扫描 mod 目录里的小文本文件，找 nexus mod 链接。
func sniffNexusID(dir string) (*detectHit, error) {
	var hits []detectHit
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if !textExts[ext] {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil || info.Size() == 0 || info.Size() > maxSniffSize {
			return nil
		}
		tf, rerr := readTextFile(p)
		if rerr != nil {
			return nil
		}
		for _, m := range nexusURLRe.FindAllStringSubmatch(tf.Text, -1) {
			id, ok := atoiSafe(m[2])
			if !ok || id <= 0 {
				continue
			}
			rel, _ := filepath.Rel(dir, p)
			hits = append(hits, detectHit{ModID: id, Domain: strings.ToLower(m[1]), File: filepath.ToSlash(rel)})
		}
		return nil
	})
	if len(hits) == 0 {
		return nil, nil
	}
	// 优先 witcher3 域，其次出现次数最多的
	sort.SliceStable(hits, func(i, j int) bool {
		wi := strings.Contains(hits[i].Domain, "witcher")
		wj := strings.Contains(hits[j].Domain, "witcher")
		if wi != wj {
			return wi
		}
		return hits[i].ModID < hits[j].ModID
	})
	return &hits[0], nil
}

// normalizeName 去掉 mod 前缀、版本号、空白与符号，只留字母数字，用于名字比对。
func normalizeName(s string) string {
	s = strings.ToLower(s)
	for _, p := range []string{"mod", "off_"} {
		s = strings.TrimPrefix(s, p)
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') {
			b.WriteRune(r)
		}
	}
	out := b.String()
	// 去掉常见的版本尾巴，如 v510 / 5 1 0
	out = regexp.MustCompile(`v?\d+(\d)*$`).ReplaceAllString(out, "")
	return out
}

type DetectCandidate struct {
	ModID  int     `json:"modId"`
	Name   string  `json:"name"`
	Author string  `json:"author"`
	Score  float64 `json:"score"`
	URL    string  `json:"url"`
}

type DetectResult struct {
	ID         string            `json:"id"`
	DirName    string            `json:"dirName"`
	Bound      bool              `json:"bound"`
	BoundBy    string            `json:"boundBy"`
	Reason     string            `json:"reason"`
	Candidates []DetectCandidate `json:"candidates"`
}

// detectOne 尝试自动绑定一个 mod；绑不上时返回候选供手动选。
func detectOne(gameDir, apiKey, domain, id string, rec *ModRecord) (*DetectResult, error) {
	res := &DetectResult{ID: id, DirName: rec.DirName, Candidates: []DetectCandidate{}}
	if rec.Nexus != nil && rec.Nexus.ModID > 0 {
		res.Bound = true
		res.BoundBy = rec.Nexus.BoundBy
		res.Reason = "已经绑定过 Nexus"
		return res, nil
	}
	dir, err := resolveModDir(gameDir, rec.DirName)
	if err != nil {
		res.Reason = "目录不存在"
		return res, nil
	}

	// 线索 1：包内文件里的 nexus 链接
	if hit, _ := sniffNexusID(dir); hit != nil {
		info, ierr := nexusModInfo(apiKey, domain, hit.ModID)
		if ierr == nil {
			b := bindingFromInfo(info, "auto-file")
			b.Version, b.VersionSource = guessInstalledVersion(apiKey, domain, hit.ModID, dirModTime(dir))
			if err := withRecord(gameDir, id, func(r *ModRecord) error {
				r.Nexus = b
				return nil
			}); err != nil {
				return nil, err
			}
			res.Bound, res.BoundBy = true, "auto-file"
			res.Reason = fmt.Sprintf("在 %s 里找到 Nexus 链接", hit.File)
			return res, nil
		}
		res.Reason = fmt.Sprintf("在 %s 里找到 mod %d，但查询 Nexus 失败：%v", hit.File, hit.ModID, ierr)
	}

	// 线索 2：按名称搜索，规范化后必须对得上
	queries := nameQueries(rec.DirName, rec.Name)
	seen := map[int]bool{}
	wantA := normalizeName(rec.DirName)
	wantB := normalizeName(rec.Name)
	for _, q := range queries {
		mods, serr := nexusSearch(apiKey, domain, q)
		if serr != nil {
			if res.Reason == "" {
				res.Reason = "搜索失败：" + serr.Error()
			}
			continue
		}
		for _, m := range mods {
			if seen[m.ID] {
				continue
			}
			seen[m.ID] = true
			got := normalizeName(m.Name)
			score := nameScore(wantA, got)
			if s2 := nameScore(wantB, got); s2 > score {
				score = s2
			}
			res.Candidates = append(res.Candidates, DetectCandidate{
				ModID: m.ID, Name: m.Name, Author: m.Author, Score: score, URL: m.URL,
			})
		}
	}
	sort.Slice(res.Candidates, func(i, j int) bool { return res.Candidates[i].Score > res.Candidates[j].Score })

	// 自动绑定判定：
	//   - 规范化名字完全相等，且只有一个候选 → 绑
	//   - 强前缀匹配（>=0.95）且没有第二个同样强的候选 → 绑
	//   - 其余情况一律交给人工选
	autoOK := false
	if len(res.Candidates) > 0 {
		top := res.Candidates[0].Score
		second := 0.0
		if len(res.Candidates) > 1 {
			second = res.Candidates[1].Score
		}
		switch {
		case top >= 0.999 && second < 0.999:
			autoOK = true
		case top >= 0.95 && second < 0.95:
			autoOK = true
		}
	}
	if autoOK {
		c := res.Candidates[0]
		info, ierr := nexusModInfo(apiKey, domain, c.ModID)
		if ierr == nil {
			b := bindingFromInfo(info, "auto-name")
			b.Version, b.VersionSource = guessInstalledVersion(apiKey, domain, c.ModID, dirModTime(dir))
			if err := withRecord(gameDir, id, func(r *ModRecord) error {
				r.Nexus = b
				return nil
			}); err != nil {
				return nil, err
			}
			res.Bound, res.BoundBy = true, "auto-name"
			res.Reason = "名称匹配：" + c.Name
			return res, nil
		}
	}
	if res.Reason == "" {
		res.Reason = "没能自动识别，需要手动绑定"
	}
	if len(res.Candidates) > 5 {
		res.Candidates = res.Candidates[:5]
	}
	return res, nil
}

// nameScore 名字相似度：完全相等 1.0，互相包含给 0.6~0.9。
func nameScore(want, got string) float64 {
	if want == "" || got == "" {
		return 0
	}
	if want == got {
		return 1
	}
	if strings.Contains(got, want) || strings.Contains(want, got) {
		short, long := want, got
		if len(short) > len(long) {
			short, long = long, short
		}
		ratio := float64(len(short)) / float64(len(long))
		// 短名是长名的前缀且占比够大（例如 modBetterTorchesNextGen
		// 对 Better Torches Next-Gen (and Remastered)）→ 视为强匹配
		if strings.HasPrefix(long, short) && ratio >= 0.6 {
			return 0.97
		}
		return 0.6 + 0.3*ratio
	}
	return 0
}

// nameQueries 生成一组搜索词：原样、去 mod 前缀、驼峰拆词、显示名。
// Nexus 的名字通配搜索对「SortEverything」这种粘连词没结果，拆成「Sort Everything」才有。
func nameQueries(dirName, displayName string) []string {
	var out []string
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		for _, e := range out {
			if strings.EqualFold(e, v) {
				return
			}
		}
		out = append(out, v)
	}
	raw := stripOff(dirName)
	add(raw)
	noMod := raw
	if len(noMod) > 3 && strings.EqualFold(noMod[:3], "mod") {
		noMod = noMod[3:]
	}
	add(noMod)
	add(splitCamel(noMod))
	if d := splitByDict(noMod); d != "" {
		add(d)
		// 去掉开头的 w3 / witcher 前缀再试一次
		for _, pre := range []string{"w3 ", "witcher ", "witcher3 "} {
			if strings.HasPrefix(d, pre) {
				add(strings.TrimSpace(strings.TrimPrefix(d, pre)))
			}
		}
	}
	add(displayName)
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

// modWords 是巫师3 mod 名里常见的词，用来把全小写粘连的目录名
// （如 fasttravelpack）切成「fast travel pack」再搜。
var modWords = []string{
	"auto", "loot", "fast", "travel", "pack", "sort", "everything", "skill", "reset",
	"dual", "sub", "subtitles", "better", "torch", "torches", "next", "gen", "remastered",
	"player", "players", "boat", "lamp", "city", "light", "menu", "hud", "camera",
	"horse", "inventory", "weight", "level", "gwent", "new", "game", "plus", "lite",
	"fix", "patch", "the", "and", "for", "of", "on", "w3", "witcher", "realistic",
	"unrestricted", "pin", "map", "quest", "item", "gear", "sword", "armor", "sign",
	"combat", "death", "blood", "weather", "time", "scale", "ui", "text", "font",
}

// splitByDict 用贪心最长匹配把粘连词切开；切不完整就返回空串。
func splitByDict(s string) string {
	lower := strings.ToLower(s)
	var words []string
	i := 0
	for i < len(lower) {
		matched := ""
		for _, w := range modWords {
			if strings.HasPrefix(lower[i:], w) && len(w) > len(matched) {
				matched = w
			}
		}
		if matched == "" {
			return ""
		}
		words = append(words, matched)
		i += len(matched)
	}
	if len(words) < 2 {
		return ""
	}
	return strings.Join(words, " ")
}

// splitCamel 把驼峰/下划线拆成空格分隔的词。
func splitCamel(s string) string {
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		if r == '_' || r == '-' || r == '.' {
			b.WriteRune(' ')
			continue
		}
		if i > 0 && r >= 'A' && r <= 'Z' {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && runes[i+1] >= 'a' && runes[i+1] <= 'z'
			if (prev >= 'a' && prev <= 'z') || (prev >= '0' && prev <= '9') ||
				(prev >= 'A' && prev <= 'Z' && nextLower) {
				b.WriteRune(' ')
			}
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func bindingFromInfo(info *NexusMod, boundBy string) *NexusBinding {
	return &NexusBinding{
		ModID:     info.ID,
		NexusName: info.Name,
		Author:    info.Author,
		URL:       info.URL,
		BoundBy:   boundBy,
	}
}

func dirModTime(dir string) time.Time {
	st, err := os.Stat(dir)
	if err != nil {
		return time.Time{}
	}
	return st.ModTime()
}

// guessInstalledVersion 用目录修改时间猜「装的是哪个文件」：
// 取上传时间不晚于目录时间、且最接近的那个文件版本。
func guessInstalledVersion(apiKey, domain string, modID int, dirTime time.Time) (string, string) {
	files, err := nexusFiles(apiKey, domain, modID)
	if err != nil || len(files) == 0 {
		return "", ""
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Uploaded > files[j].Uploaded })
	if dirTime.IsZero() {
		return files[0].Version, "guess"
	}
	var pick *NexusFile
	for i := range files {
		f := files[i]
		if f.Uploaded == 0 {
			continue
		}
		up := time.Unix(f.Uploaded, 0)
		if up.After(dirTime.Add(24 * time.Hour)) {
			continue // 目录比它还早，说明不是这个
		}
		if pick == nil || up.After(time.Unix(pick.Uploaded, 0)) {
			p := f
			pick = &p
		}
	}
	if pick == nil {
		return files[len(files)-1].Version, "guess"
	}
	return pick.Version, "guess"
}
