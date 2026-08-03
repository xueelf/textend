use tauri::Builder;
#[cfg(any(target_os = "windows", target_os = "macos"))]
use tauri::{Emitter, WindowEvent};
#[cfg(target_os = "macos")]
use tauri::{Manager, RunEvent};
use tauri_plugin_window_state::StateFlags;

pub fn run() {
    Builder::default()
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_fs::init())
        .plugin(tauri_plugin_process::init())
        .plugin(
            tauri_plugin_window_state::Builder::new()
                .with_state_flags(StateFlags::POSITION | StateFlags::SIZE | StateFlags::MAXIMIZED)
                .build(),
        )
        .on_window_event(|window, event| {
            #[cfg(target_os = "windows")]
            if let WindowEvent::CloseRequested { api, .. } = event {
                api.prevent_close();
                let _ = window.emit("app-exit-requested", ());
            }

            #[cfg(target_os = "macos")]
            if let WindowEvent::CloseRequested { api, .. } = event {
                api.prevent_close();
                let _ = window.emit("window-close-requested", ());
            }
        })
        .build(tauri::generate_context!())
        .expect("error while running tauri application")
        .run(|_app, _event| {
            /*
             * https://github.com/tauri-apps/tauri/issues/9198
             * TODO: Tauri 修复 macOS ExitRequested 后，复用 app-exit-requested 的 Hot Exit 流程。
             */
            #[cfg(target_os = "macos")]
            if let RunEvent::Reopen { .. } = _event {
                if let Some(window) = _app.get_webview_window("main") {
                    let _ = window.show();
                    let _ = window.set_focus();
                }
            }
        });
}
