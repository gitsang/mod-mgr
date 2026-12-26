package main

import "testing"

func TestParseNxm(t *testing.T) {
	ok := []struct {
		raw    string
		game   string
		modID  int
		fileID int
	}{
		{"nxm://witcher3/mods/1234/files/5678?key=abc&expires=4102444800&user_id=99", "witcher3", 1234, 5678},
		{`"nxm://witcher3/mods/1/files/2?key=k&expires=4102444800"`, "witcher3", 1, 2},
		{"nxm://witcher3/mods/7/files/8?key=k", "witcher3", 7, 8},
	}
	for _, c := range ok {
		l, err := parseNxm(c.raw)
		if err != nil {
			t.Fatalf("parseNxm(%q) 报错: %v", c.raw, err)
		}
		if l.Game != c.game || l.ModID != c.modID || l.FileID != c.fileID {
			t.Fatalf("parseNxm(%q) = %+v", c.raw, l)
		}
	}

	bad := []string{
		"https://www.nexusmods.com/witcher3/mods/1234",
		"nxm://witcher3/mods/1234?key=abc",                   // 缺 files 段
		"nxm://witcher3/mods/1234/files/5678",                // 缺 key
		"nxm://witcher3/collections/abc/revisions/1?key=abc", // collections 不支持
		"nxm://witcher3/mods/x/files/5678?key=abc",           // modID 非数字
		"nxm://witcher3/mods/1/files/2?key=abc&expires=1",    // 已过期
	}
	for _, raw := range bad {
		if l, err := parseNxm(raw); err == nil {
			t.Fatalf("parseNxm(%q) 应当报错，却得到 %+v", raw, l)
		}
	}
}

func TestParseDownloadLinkResponse(t *testing.T) {
	arr := []byte(`[{"name":"Nexus CDN","short_name":"Nexus CDN","URI":"https://cdn.example/a.zip"},
	                {"name":"Mirror","URI":"https://cdn.example/b.zip"}]`)
	uri, err := parseDownloadLinkResponse(arr)
	if err != nil || uri != "https://cdn.example/a.zip" {
		t.Fatalf("数组形式解析失败: %q %v", uri, err)
	}

	obj := []byte(`{"URI":"https://cdn.example/c.zip"}`)
	uri, err = parseDownloadLinkResponse(obj)
	if err != nil || uri != "https://cdn.example/c.zip" {
		t.Fatalf("对象形式解析失败: %q %v", uri, err)
	}

	if _, err := parseDownloadLinkResponse([]byte(`[]`)); err == nil {
		t.Fatal("空数组应当报错")
	}
}

func TestIsOurHandler(t *testing.T) {
	if !isOurHandler(`"C:\x\w3modmgr.exe" --nxm "%1"`) {
		t.Fatal("应识别为自己的处理器")
	}
	if isOurHandler(`"C:\Program Files\Vortex\Vortex.exe" "%1"`) {
		t.Fatal("Vortex 不应被识别为自己的处理器")
	}
	if isOurHandler("") {
		t.Fatal("空串不应被识别为自己的处理器")
	}
}
