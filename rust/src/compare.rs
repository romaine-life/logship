//! The crate against the Go package: `go test -run '^TestCompare$' .`
//! (compare_windows_test.go) writes Go's answers to `$CMP_DIR/go-logship.json`, and this
//! replays each and prints every difference. Without `CMP_DIR` it does nothing. README.md,
//! Testing.

use std::path::Path;

use serde_json::Value;

use crate::{Config, Source, expand, registered};

fn s(v: &Value) -> String {
    v.as_str().unwrap_or_default().to_string()
}

fn sources(v: &Value) -> Vec<Source> {
    v.as_array()
        .map(|a| {
            a.iter()
                .map(|x| Source {
                    app: s(&x["app"]),
                    path: s(&x["path"]),
                    third_party: s(&x["thirdParty"]),
                })
                .collect()
        })
        .unwrap_or_default()
}

#[test]
fn every_answer_is_gos() {
    let Some(dir) = std::env::var_os("CMP_DIR") else {
        println!("CMP_DIR not set");
        return;
    };
    let text = std::fs::read_to_string(Path::new(&dir).join("go-logship.json")).unwrap();
    let go: Value = serde_json::from_str(&text).unwrap();
    for (k, v) in go["env"].as_object().unwrap() {
        // SAFETY: this is the crate's only test that reads the environment, and it sets
        // these before any call that does.
        unsafe { std::env::set_var(k, v.as_str().unwrap()) };
    }
    let (mut n, mut bad) = (0, 0);
    let mut diff = |what: &str, go: &str, rust: &str| {
        n += 1;
        if go != rust {
            bad += 1;
            if bad <= 10 {
                println!("DIFF {what}\n  go:   {go:?}\n  rust: {rust:?}");
            }
        }
    };
    for c in go["configs"].as_array().unwrap() {
        let cfg = &c["config"];
        let config = Config {
            pc: s(&cfg["pc"]),
            share: s(&cfg["share"]),
            sources: if c["nil"].as_bool().unwrap() {
                None
            } else {
                Some(sources(&cfg["sources"]))
            },
        };
        let got = String::from_utf8(gojson::marshal_indent(&config, "", "  ").unwrap()).unwrap();
        diff("config", c["text"].as_str().unwrap(), &got);
    }
    let base = std::env::temp_dir().join(format!("logship-cmp-{}", std::process::id()));
    for (i, c) in go["folders"].as_array().unwrap().iter().enumerate() {
        let d = base.join(i.to_string());
        let files = c["files"].as_array();
        if files.is_some() {
            std::fs::create_dir_all(&d).unwrap();
        }
        for f in files.into_iter().flatten() {
            let p = d.join(f["name"].as_str().unwrap());
            if f["dir"].as_bool() == Some(true) {
                std::fs::create_dir_all(&p).unwrap();
            } else {
                std::fs::write(&p, f["text"].as_str().unwrap()).unwrap();
            }
        }
        let got = registered(d.to_str().unwrap());
        diff(
            &format!("folder {i} {}", c["files"]),
            &format!("{:?}", sources(&c["got"])),
            &format!("{got:?}"),
        );
    }
    let _ = std::fs::remove_dir_all(&base);
    for e in go["expanded"].as_array().unwrap() {
        let input = e[0].as_str().unwrap();
        diff(
            &format!("expand {input:?}"),
            e[1].as_str().unwrap(),
            &expand(input),
        );
    }
    println!("{n} cases, {bad} different");
    assert_eq!(bad, 0);
}
