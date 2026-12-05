//! Go's sources_windows.go: the logs installed apps declare, and Windows' %VAR% expansion.

use gojson::{Cx, Decode, Json};

use crate::Source;

/// Go's `recordLog`: one log in at-update's record, an object, or its path alone in a
/// record written before logs had names.
#[derive(Default)]
struct RecordLog {
    app: String,
    path: String,
    third_party: String,
}

gojson::go_struct! {
    struct Plain as "logship.plain" {
        pub app: String = "app" as "string",
        pub path: String = "path" as "string",
        pub third_party: String = "thirdParty" as "string",
    }
}

impl Decode for RecordLog {
    // Go's UnmarshalJSON: a string is the path alone; anything else decodes as the
    // plain object (null leaves it as it was).
    fn decode(&mut self, v: &Json, go: &str, cx: &mut Cx) {
        if let Json::String(s) = v {
            *self = RecordLog {
                path: s.as_str().to_string(),
                ..Default::default()
            };
            return;
        }
        let mut plain = Plain {
            app: std::mem::take(&mut self.app),
            path: std::mem::take(&mut self.path),
            third_party: std::mem::take(&mut self.third_party),
        };
        let mut inner = Cx::default();
        plain.decode(v, go, &mut inner);
        self.app = plain.app;
        self.path = plain.path;
        self.third_party = plain.third_party;
        if let Some(err) = inner.take_error() {
            cx.fail_with(err);
        }
    }

    fn go_type() -> String {
        "logship.recordLog".to_string()
    }
}

#[derive(Default)]
struct Record {
    app: String,
    logs: Vec<RecordLog>,
}

impl Decode for Record {
    fn decode(&mut self, v: &Json, go: &str, cx: &mut Cx) {
        let fields: &mut [(&'static str, &str, &mut dyn Decode)] = &mut [
            ("app", "string", &mut self.app),
            ("logs", "[]logship.recordLog", &mut self.logs),
        ];
        cx.object(v, go, fields)
    }

    fn go_type() -> String {
        "struct { App string \"json:\\\"app\\\"\"; Logs []logship.recordLog \"json:\\\"logs\\\"\" }"
            .to_string()
    }
}

/// Go's `Registered`: the logs every installed app declares (AHT-231), each app's record in
/// at-update's registered folder (`%LOCALAPPDATA%\at-update\registered\<app>.json`), whose
/// logs name the app their lines go by (the app's own by default), with each %VAR% in
/// their paths expanded. A record that can't be read is skipped; the next change to the
/// folder reads it again. Go's nil is an empty list.
pub fn registered(dir: &str) -> Vec<Source> {
    let mut files = gopath::glob(&gopath::join(&[dir, "*.json"])).unwrap_or_default();
    files.sort();
    let mut out = Vec::new();
    for file in files {
        let Ok(b) = std::fs::read(&file) else {
            continue;
        };
        let Ok(rec) = gojson::unmarshal::<Record>(&b) else {
            continue;
        };
        for l in rec.logs {
            let app = if l.app.is_empty() {
                rec.app.clone()
            } else {
                l.app
            };
            if app.is_empty() || l.path.is_empty() {
                continue;
            }
            out.push(Source {
                app,
                path: expand(&l.path),
                third_party: l.third_party,
            });
        }
    }
    out
}

/// Go's `Expand`: `s` with each %VAR% replaced by this process's environment, as Windows
/// expands it; `s` itself when Windows can't.
pub fn expand(s: &str) -> String {
    use windows_sys::Win32::System::Environment::ExpandEnvironmentStringsW;
    if s.contains('\0') {
        return s.to_string();
    }
    let src: Vec<u16> = s.encode_utf16().chain(std::iter::once(0)).collect();
    // SAFETY: src is NUL-terminated; a null buffer of size 0 asks for the size.
    let n = unsafe { ExpandEnvironmentStringsW(src.as_ptr(), std::ptr::null_mut(), 0) };
    if n == 0 {
        return s.to_string();
    }
    let mut out = vec![0u16; n as usize];
    // SAFETY: out holds n u16s, the size Windows asked for.
    let got = unsafe { ExpandEnvironmentStringsW(src.as_ptr(), out.as_mut_ptr(), n) };
    if got == 0 {
        return s.to_string();
    }
    let end = out.iter().position(|&c| c == 0).unwrap_or(out.len());
    String::from_utf16_lossy(&out[..end])
}
