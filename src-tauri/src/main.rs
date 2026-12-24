// Tauri 外壳：启动 Go sidecar（内嵌前端的 HTTP 服务），然后打开窗口指向它。
// 注意：本文件为脚手架，尚未在本机验证编译（需要先安装 Rust + MSVC 工具链）。

#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

use std::time::Duration;
use tauri::Manager;
use tauri_plugin_shell::ShellExt;

const PORT: u16 = 8787;

fn main() {
    tauri::Builder::default()
        .plugin(tauri_plugin_shell::init())
        .setup(|app| {
            // 启动 Go sidecar；它会自己读 %APPDATA%\w3modmgr\config.json
            let sidecar = app
                .shell()
                .sidecar("w3modmgr")?
                .args(["--open=false", &format!("--port={}", PORT)]);
            let (_rx, _child) = sidecar.spawn()?;

            // 等服务起来再开窗口
            std::thread::sleep(Duration::from_millis(1500));

            let url = format!("http://127.0.0.1:{}/", PORT).parse()?;
            tauri::WebviewWindowBuilder::new(app, "main", tauri::WebviewUrl::External(url))
                .title("w3modmgr · 巫师3 模组管理器")
                .inner_size(1180.0, 840.0)
                .min_inner_size(900.0, 600.0)
                .build()?;
            Ok(())
        })
        .run(tauri::generate_context!())
        .expect("w3modmgr 启动失败");
}
