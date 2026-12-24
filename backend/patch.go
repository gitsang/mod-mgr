package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type PatchItem struct {
	Kind   string `json:"kind"` // func | var
	Name   string `json:"name"`
	Class  string `json:"class"`  // 本体中所属类
	Line   int    `json:"line"`   // 本体中的行号
	Sig    string `json:"sig"`
	OK     bool   `json:"ok"`     // mod 文件里能否定位到同名类
	Note   string `json:"note"`
	Target string `json:"target"` // mod 文件中的目标类
}

type PatchPlan struct {
	Mod      string      `json:"mod"`
	RelPath  string      `json:"relPath"`
	ModPath  string      `json:"modPath"`
	Items    []PatchItem `json:"items"`
	CanApply bool        `json:"canApply"`
	Reason   string      `json:"reason"`
}

type PatchBackup struct {
	ID      string    `json:"id"`
	Mod     string    `json:"mod"`
	RelPath string    `json:"relPath"`
	ModPath string    `json:"modPath"`
	Time    time.Time `json:"time"`
	Items   []string  `json:"items"`
	BakFile string    `json:"bakFile"`
	Rolled  bool      `json:"rolled"`
}

func sanitizeRel(rel string) string {
	r := strings.ReplaceAll(rel, "/", "__")
	r = strings.ReplaceAll(r, "\\", "__")
	r = strings.ReplaceAll(r, ":", "_")
	return r
}

func modScriptPath(gameDir, modName, rel string) (string, error) {
	dir, err := resolveModDir(gameDir, modName)
	if err != nil {
		return "", err
	}
	p := filepath.Join(dir, "content", "scripts", filepath.FromSlash(rel))
	if !isFile(p) {
		return "", fmt.Errorf("mod 脚本不存在: %s", rel)
	}
	return p, nil
}

func planPatch(gameDir, modName, rel string) (*PatchPlan, error) {
	basePath := filepath.Join(baseScriptsDir(gameDir), filepath.FromSlash(rel))
	if !isFile(basePath) {
		return nil, fmt.Errorf("本体脚本不存在: %s", rel)
	}
	modPath, err := modScriptPath(gameDir, modName, rel)
	if err != nil {
		return nil, err
	}
	bt, err := readTextFile(basePath)
	if err != nil {
		return nil, err
	}
	mt, err := readTextFile(modPath)
	if err != nil {
		return nil, err
	}
	bp := parseScript(bt.Text)
	mp := parseScript(mt.Text)

	plan := &PatchPlan{Mod: modName, RelPath: rel, ModPath: modPath, Items: []PatchItem{}}
	mm := mp.funcMap()
	for name, bf := range bp.funcMap() {
		if _, ok := mm[name]; ok {
			continue
		}
		it := PatchItem{Kind: "func", Name: name, Class: bf.Class, Line: bf.Line, Sig: bf.Signature, Target: bf.Class}
		if bf.Class == "" {
			it.Note = "本体中未识别到所属类，无法定位插入点"
		} else if mp.class(bf.Class) == nil {
			it.Note = fmt.Sprintf("mod 文件中找不到类 %s", bf.Class)
		} else {
			it.OK = true
		}
		plan.Items = append(plan.Items, it)
	}
	mv := mp.varMap()
	for name, bv := range bp.varMap() {
		if _, ok := mv[name]; ok {
			continue
		}
		it := PatchItem{Kind: "var", Name: name, Class: bv.Class, Line: bv.Line, Sig: strings.TrimSpace(bv.Block), Target: bv.Class}
		if bv.Class == "" {
			it.Note = "本体中未识别到所属类，无法定位插入点"
		} else if mp.class(bv.Class) == nil {
			it.Note = fmt.Sprintf("mod 文件中找不到类 %s", bv.Class)
		} else {
			it.OK = true
		}
		plan.Items = append(plan.Items, it)
	}
	sort.Slice(plan.Items, func(i, j int) bool {
		if plan.Items[i].Kind != plan.Items[j].Kind {
			return plan.Items[i].Kind == "var" // 变量先插
		}
		return plan.Items[i].Line < plan.Items[j].Line
	})
	for _, it := range plan.Items {
		if it.OK {
			plan.CanApply = true
		}
	}
	if len(plan.Items) == 0 {
		plan.Reason = "没有需要修补的内容"
	} else if !plan.CanApply {
		plan.Reason = "所有缺失项都无法定位插入点"
	}
	return plan, nil
}

type insertion struct {
	pos  int
	text string
}

// applyPatch 把本体中缺失的函数/变量写入 mod 覆盖文件，写前备份。
func applyPatch(gameDir, modName, rel string, names []string) (*PatchBackup, error) {
	if len(names) == 0 {
		return nil, fmt.Errorf("未指定要修补的条目")
	}
	basePath := filepath.Join(baseScriptsDir(gameDir), filepath.FromSlash(rel))
	modPath, err := modScriptPath(gameDir, modName, rel)
	if err != nil {
		return nil, err
	}
	bt, err := readTextFile(basePath)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(modPath)
	if err != nil {
		return nil, err
	}
	mt := decodeText(raw)
	bp := parseScript(bt.Text)
	mp := parseScript(mt.Text)

	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	bf := bp.funcMap()
	bv := bp.varMap()

	var ins []insertion
	applied := []string{}

	// 变量：插到类体开头
	for name, v := range bv {
		if !want[name] {
			continue
		}
		c := mp.class(v.Class)
		if c == nil {
			continue
		}
		block := reindent(v.Block, indentOfBlock(v.Block), c.Indent+"\t")
		ins = append(ins, insertion{pos: c.BodyStart, text: "\n" + block})
		applied = append(applied, "var:"+name)
	}
	// 函数：插到类体结尾（'}' 之前）
	for name, f := range bf {
		if !want[name] {
			continue
		}
		c := mp.class(f.Class)
		if c == nil {
			continue
		}
		block := reindent(f.Block, indentOfBlock(f.Block), c.Indent+"\t")
		ins = append(ins, insertion{pos: c.BodyEnd, text: "\n" + block + "\n"})
		applied = append(applied, "func:"+name)
	}
	if len(ins) == 0 {
		return nil, fmt.Errorf("没有可应用的条目（可能类名对不上）")
	}

	// 同一位置的多条插入按原顺序拼接；位置从后往前应用，避免偏移错乱
	grouped := map[int]string{}
	var order []int
	for _, it := range ins {
		if _, ok := grouped[it.pos]; !ok {
			order = append(order, it.pos)
		}
		grouped[it.pos] += it.text
	}
	sort.Sort(sort.Reverse(sort.IntSlice(order)))
	text := mt.Text
	for _, pos := range order {
		if pos < 0 || pos > len(text) {
			continue
		}
		text = text[:pos] + grouped[pos] + text[pos:]
	}

	// 备份原文件
	ts := time.Now().Format("20060102-150405")
	dir := filepath.Join(patchBackupDir(), modName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	id := fmt.Sprintf("%s.%s", sanitizeRel(rel), ts)
	bakFile := filepath.Join(dir, id+".bak")
	if err := os.WriteFile(bakFile, raw, 0o644); err != nil {
		return nil, err
	}
	rec := PatchBackup{
		ID: id, Mod: modName, RelPath: rel, ModPath: modPath,
		Time: time.Now(), Items: applied, BakFile: bakFile,
	}
	mb, _ := json.MarshalIndent(rec, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, id+".json"), mb, 0o644); err != nil {
		return nil, err
	}

	out := &TextFile{Encoding: mt.Encoding, Text: text, CRLF: mt.CRLF}
	if err := out.write(modPath); err != nil {
		return nil, err
	}
	return &rec, nil
}

func listPatchBackups() []PatchBackup {
	var out []PatchBackup
	_ = filepath.WalkDir(patchBackupDir(), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(p), ".json") {
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return nil
		}
		var rec PatchBackup
		if json.Unmarshal(b, &rec) != nil {
			return nil
		}
		out = append(out, rec)
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	return out
}

// rollbackPatch 用最近一次备份还原 mod 脚本文件。
func rollbackPatch(gameDir, id string) (string, error) {
	for _, rec := range listPatchBackups() {
		if rec.ID != id {
			continue
		}
		if !isFile(rec.BakFile) {
			return "", fmt.Errorf("备份文件丢失: %s", rec.BakFile)
		}
		if !isFile(rec.ModPath) {
			return "", fmt.Errorf("目标文件不存在: %s", rec.ModPath)
		}
		// 当前内容也存一份，方便再次撤销回滚
		if cur, err := os.ReadFile(rec.ModPath); err == nil {
			_ = os.WriteFile(rec.BakFile+".pre-rollback", cur, 0o644)
		}
		b, err := os.ReadFile(rec.BakFile)
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(rec.ModPath, b, 0o644); err != nil {
			return "", err
		}
		rec.Rolled = true
		if mb, e := json.MarshalIndent(rec, "", "  "); e == nil {
			_ = os.WriteFile(filepath.Join(filepath.Dir(rec.BakFile), rec.ID+".json"), mb, 0o644)
		}
		return rec.ModPath, nil
	}
	return "", fmt.Errorf("找不到补丁记录: %s", id)
}
