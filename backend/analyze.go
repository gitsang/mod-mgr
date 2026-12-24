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

// ---------- 数据结构 ----------

type MissingItem struct {
	Name   string   `json:"name"`
	Kind   string   `json:"kind"` // func | var
	Class  string   `json:"class"`
	Line   int      `json:"line"`
	Sig    string   `json:"sig"`
	UsedIn []string `json:"usedIn"`
	Fatal  bool     `json:"fatal"`
}

type OverrideReport struct {
	Mod       string        `json:"mod"`
	RelPath   string        `json:"relPath"`
	ModPath   string        `json:"modPath"`
	BaseMTime time.Time     `json:"baseMTime"`
	ModMTime  time.Time     `json:"modMTime"`
	BaseNewer bool          `json:"baseNewer"`
	Missing   []MissingItem `json:"missing"`
	Severity  string        `json:"severity"` // fatal | warn | ok
}

type Conflict struct {
	RelPath string   `json:"relPath"`
	Mods    []string `json:"mods"`
}

type AnalysisSummary struct {
	Overrides int `json:"overrides"`
	Fatal     int `json:"fatal"`
	Warn      int `json:"warn"`
	OK        int `json:"ok"`
	Conflicts int `json:"conflicts"`
}

type Analysis struct {
	Overrides   []OverrideReport `json:"overrides"`
	Conflicts   []Conflict       `json:"conflicts"`
	Merged      bool             `json:"merged"`
	MergedPath  string           `json:"mergedPath"`
	Summary     AnalysisSummary  `json:"summary"`
	BaseScripts int              `json:"baseScripts"`
	GeneratedAt time.Time        `json:"generatedAt"`
}

// ---------- 调用点索引 ----------

type refIndex struct {
	key   string
	built time.Time
	refs  map[string][]string
}

var globalRefIndex *refIndex

var callRe = regexp.MustCompile(`([A-Za-z_]\w*)\s*\(`)

var skipTokens = map[string]bool{
	"if": true, "while": true, "for": true, "switch": true, "catch": true,
	"return": true, "function": true, "else": true, "and": true, "or": true,
	"not": true, "in": true, "new": true, "sizeof": true,
}

func indexFileRefs(tag, text string, refs map[string][]string) {
	lastNL := -1
	line := 1
	for _, m := range callRe.FindAllStringSubmatchIndex(text, -1) {
		idx := m[0]
		// 计算行号（增量）
		for {
			next := strings.IndexByte(text[lastNL+1:idx], '\n')
			if next < 0 {
				break
			}
			lastNL = lastNL + 1 + next
			line++
		}
		tok := text[m[2]:m[3]]
		if skipTokens[tok] {
			continue
		}
		refs[tok] = append(refs[tok], fmt.Sprintf("%s:%d", tag, line))
	}
}

func indexSignature(gameDir string, mods []ModInfo) string {
	var sb strings.Builder
	sb.WriteString(gameDir)
	for _, m := range mods {
		if m.Enabled {
			sb.WriteString("|" + m.Name + "@" + m.ModTime.Format(time.RFC3339))
		}
	}
	return sb.String()
}

func getRefIndex(gameDir string, mods []ModInfo, force bool) *refIndex {
	key := indexSignature(gameDir, mods)
	if !force && globalRefIndex != nil && globalRefIndex.key == key && time.Since(globalRefIndex.built) < 10*time.Minute {
		return globalRefIndex
	}
	refs := map[string][]string{}
	base := baseScriptsDir(gameDir)
	count := 0
	_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(p), ".ws") {
			return nil
		}
		tf, rerr := readTextFile(p)
		if rerr != nil {
			return nil
		}
		rel, _ := filepath.Rel(base, p)
		indexFileRefs("base/"+filepath.ToSlash(rel), tf.Text, refs)
		count++
		return nil
	})
	for _, m := range mods {
		if !m.Enabled {
			continue
		}
		for _, rel := range m.Scripts {
			p := filepath.Join(m.Path, "content", "scripts", filepath.FromSlash(rel))
			tf, rerr := readTextFile(p)
			if rerr != nil {
				continue
			}
			indexFileRefs(m.Name+"/"+rel, tf.Text, refs)
		}
	}
	globalRefIndex = &refIndex{key: key, built: time.Now(), refs: refs}
	return globalRefIndex
}

// ---------- 分析 ----------

func analyze(gameDir string, force bool) (*Analysis, error) {
	mods, err := scanMods(gameDir)
	if err != nil {
		return nil, err
	}
	idx := getRefIndex(gameDir, mods, force)
	base := baseScriptsDir(gameDir)

	an := &Analysis{GeneratedAt: time.Now(), Overrides: []OverrideReport{}, Conflicts: []Conflict{}}
	overrideByPath := map[string][]string{}

	for _, m := range mods {
		if !m.Enabled {
			continue
		}
		for _, rel := range m.Overrides {
			overrideByPath[rel] = append(overrideByPath[rel], m.Name)

			basePath := filepath.Join(base, filepath.FromSlash(rel))
			modPath := filepath.Join(m.Path, "content", "scripts", filepath.FromSlash(rel))
			bt, err1 := readTextFile(basePath)
			mt, err2 := readTextFile(modPath)
			if err1 != nil || err2 != nil {
				continue
			}
			bp := parseScript(bt.Text)
			mp := parseScript(mt.Text)

			rep := OverrideReport{Mod: m.Name, RelPath: rel, ModPath: modPath, Missing: []MissingItem{}}
			if bi, e := os.Stat(basePath); e == nil {
				rep.BaseMTime = bi.ModTime()
			}
			if mi, e := os.Stat(modPath); e == nil {
				rep.ModMTime = mi.ModTime()
			}
			rep.BaseNewer = rep.BaseMTime.After(rep.ModMTime)

			mm := mp.funcMap()
			for name, bf := range bp.funcMap() {
				if _, ok := mm[name]; ok {
					continue
				}
				item := MissingItem{
					Name: name, Kind: "func", Class: bf.Class, Line: bf.Line, Sig: bf.Signature,
					UsedIn: []string{},
				}
				selfTag := "base/" + rel
				for _, r := range idx.refs[name] {
					// 排除本体里的定义行本身
					if strings.HasPrefix(r, selfTag+":") {
						if r == fmt.Sprintf("%s:%d", selfTag, bf.Line) {
							continue
						}
					}
					item.UsedIn = append(item.UsedIn, r)
				}
				item.Fatal = len(item.UsedIn) > 0
				rep.Missing = append(rep.Missing, item)
			}

			mv := mp.varMap()
			for name, bv := range bp.varMap() {
				if _, ok := mv[name]; ok {
					continue
				}
				rep.Missing = append(rep.Missing, MissingItem{
					Name: name, Kind: "var", Class: bv.Class, Line: bv.Line,
					Sig: strings.TrimSpace(bv.Block),
				})
			}

			sort.Slice(rep.Missing, func(i, j int) bool {
				if rep.Missing[i].Fatal != rep.Missing[j].Fatal {
					return rep.Missing[i].Fatal
				}
				if rep.Missing[i].Kind != rep.Missing[j].Kind {
					return rep.Missing[i].Kind == "func"
				}
				return rep.Missing[i].Name < rep.Missing[j].Name
			})

			rep.Severity = "ok"
			for _, it := range rep.Missing {
				if it.Fatal {
					rep.Severity = "fatal"
					break
				}
				rep.Severity = "warn"
			}
			an.Overrides = append(an.Overrides, rep)
		}
	}

	for rel, mods := range overrideByPath {
		if len(mods) > 1 {
			sort.Strings(mods)
			an.Conflicts = append(an.Conflicts, Conflict{RelPath: rel, Mods: mods})
		}
	}
	sort.Slice(an.Conflicts, func(i, j int) bool { return an.Conflicts[i].RelPath < an.Conflicts[j].RelPath })

	// 严重度排序：fatal → warn → ok
	rank := map[string]int{"fatal": 0, "warn": 1, "ok": 2}
	sort.Slice(an.Overrides, func(i, j int) bool {
		if rank[an.Overrides[i].Severity] != rank[an.Overrides[j].Severity] {
			return rank[an.Overrides[i].Severity] < rank[an.Overrides[j].Severity]
		}
		return an.Overrides[i].RelPath < an.Overrides[j].RelPath
	})

	an.MergedPath = filepath.Join(modsRoot(gameDir), "mod0000_MergedFiles")
	an.Merged = isDir(an.MergedPath)

	for _, r := range an.Overrides {
		an.Summary.Overrides++
		switch r.Severity {
		case "fatal":
			an.Summary.Fatal++
		case "warn":
			an.Summary.Warn++
		default:
			an.Summary.OK++
		}
	}
	an.Summary.Conflicts = len(an.Conflicts)

	count := 0
	_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(strings.ToLower(p), ".ws") {
			count++
		}
		return nil
	})
	an.BaseScripts = count
	return an, nil
}
