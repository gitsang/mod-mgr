// Tauri 外壳：启动 Go sidecar（内嵌前端的 HTTP 服务），等它就绪后把窗口导航过去。
// 窗口由 tauri.conf.json 声明并由框架创建（先隐藏），这里只负责 sidecar 与导航显示。
// 窗口关闭时一并结束 sidecar，避免端口被占住。

#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

use std::net::{SocketAddr, TcpListener, TcpStream};
use std::path::{Path, PathBuf};
use std::sync::Mutex;
use std::time::{Duration, Instant};

use tauri::{Manager, RunEvent};
use tauri_plugin_shell::process::CommandChild;
use tauri_plugin_shell::ShellExt;

/// 首选端口；被占用时自动换一个空闲端口。
const PREFERRED_PORT: u16 = 8787;

/// sidecar 名字必须与外壳 exe（w3modmgr.exe）不同，否则会解析到自己。
const SIDECAR_STEM: &str = "w3modmgr-server";

/// 保存 sidecar 进程句柄，退出时用于收尾。
struct Sidecar(Mutex<Option<CommandChild>>);

/// 找一个可用端口：先试首选端口，不行就向系统要一个空闲端口。
fn pick_port() -> u16 {
    if TcpListener::bind(("127.0.0.1", PREFERRED_PORT)).is_ok() {
        return PREFERRED_PORT;
    }
    TcpListener::bind("127.0.0.1:0")
        .and_then(|l| l.local_addr())
        .map(|a| a.port())
        .unwrap_or(PREFERRED_PORT)
}

/// 定位 Go sidecar 可执行文件。
///
/// tauri-build 会把 `externalBin` 复制到外壳 exe 同目录（打包后也在那里），
/// 所以先找 exe 旁边；直接 `cargo build` 且尚未复制时回退到源码树 `binaries/`。
fn resolve_sidecar() -> Result<PathBuf, String> {
    let triple = "x86_64-pc-windows-msvc";
    let exe_dir = std::env::current_exe()
        .map_err(|e| format!("无法获取当前 exe 路径: {e}"))?
        .parent()
        .map(Path::to_path_buf)
        .ok_or_else(|| "当前 exe 没有父目录".to_string())?;

    let mut candidates: Vec<PathBuf> = vec![
        exe_dir.join(format!("{SIDECAR_STEM}.exe")),
        exe_dir.join(SIDECAR_STEM),
        exe_dir
            .join("binaries")
            .join(format!("{SIDECAR_STEM}-{triple}.exe")),
        Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("binaries")
            .join(format!("{SIDECAR_STEM}-{triple}.exe")),
    ];
    candidates.dedup();

    for c in &candidates {
        if c.is_file() {
            return Ok(c.clone());
        }
    }
    Err(format!(
        "找不到 Go sidecar（{SIDECAR_STEM}），已尝试：\n  {}",
        candidates
            .iter()
            .map(|p| p.display().to_string())
            .collect::<Vec<_>>()
            .join("\n  ")
    ))
}

/// 轮询等待 Go 服务开始监听。
fn wait_ready(port: u16, timeout: Duration) -> bool {
    let addr = SocketAddr::from(([127, 0, 0, 1], port));
    let start = Instant::now();
    while start.elapsed() < timeout {
        if TcpStream::connect_timeout(&addr, Duration::from_millis(300)).is_ok() {
            return true;
        }
        std::thread::sleep(Duration::from_millis(150));
    }
    false
}

fn main() {
    let app = tauri::Builder::default()
        .plugin(tauri_plugin_shell::init())
        .manage(Sidecar(Mutex::new(None)))
        .setup(|app| {
            let sidecar_path = resolve_sidecar()?;
            let port = pick_port();
            eprintln!("[w3modmgr] sidecar: {}", sidecar_path.display());
            eprintln!("[w3modmgr] 端口: {port}");

            // 启动 Go sidecar；它自己读 %APPDATA%\w3modmgr\config.json
            let (_rx, child) = app
                .shell()
                .command(&sidecar_path)
                .args(["--open=false", &format!("--port={port}")])
                .spawn()?;
            *app.state::<Sidecar>().0.lock().unwrap() = Some(child);

            // 等 sidecar 就绪后把窗口导航过去并显示。
            let handle = app.handle().clone();
            std::thread::spawn(move || {
                if !wait_ready(port, Duration::from_secs(15)) {
                    eprintln!("[w3modmgr] Go sidecar 未在 15 秒内就绪（127.0.0.1:{port}）");
                    handle.exit(1);
                    return;
                }
                let Some(win) = handle.get_webview_window("main") else {
                    eprintln!("[w3modmgr] 找不到窗口 main");
                    handle.exit(1);
                    return;
                };
                let url = match format!("http://127.0.0.1:{port}/").parse() {
                    Ok(u) => u,
                    Err(e) => {
                        eprintln!("[w3modmgr] URL 解析失败: {e}");
                        handle.exit(1);
                        return;
                    }
                };
                if let Err(e) = win.navigate(url) {
                    eprintln!("[w3modmgr] 导航失败: {e}");
                    handle.exit(1);
                    return;
                }
                let _ = win.show();
                let _ = win.set_focus();
                eprintln!("[w3modmgr] 界面就绪: http://127.0.0.1:{port}/");
            });
            Ok(())
        })
        .build(tauri::generate_context!())
        .expect("w3modmgr 启动失败");

    app.run(|handle, event| {
        if let RunEvent::Exit = event {
            if let Some(child) = handle.state::<Sidecar>().0.lock().unwrap().take() {
                let _ = child.kill();
            }
        }
    });
}
