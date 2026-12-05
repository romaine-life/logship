//! logship in Rust: the Go package's behaviour arrives here a part at a time, each part
//! compared with the Go before it lands (ATT-93, ATT-52). The Go package beside it stays until
//! its last Go user has converted.
//!
//! This part is what home-sync takes (HOMECFG-266): `Source` and `Config`, which home-sync
//! writes for log-ship as Go's `json.MarshalIndent` writes them, and `registered`, the logs
//! each installed app declares in at-update's records, with `expand`. The shipper, its
//! watcher and its status come in a later part.

#[cfg(windows)]
mod sources;

#[cfg(all(test, windows))]
mod compare;

#[cfg(windows)]
pub use sources::{expand, registered};

gojson::go_struct! {
    /// Go's `Source`: one log, a file or a pattern for several, and the app its lines go
    /// by. `third_party`, when set, says why the source never writes the standard line (a
    /// program we don't write): its lines ship unchecked.
    pub struct Source as "logship.Source" {
        pub app: String = "app" as "string",
        pub path: String = "path" as "string",
        #[serde(skip_serializing_if = "String::is_empty")]
        pub third_party: String = "thirdParty" as "string",
    }
}

gojson::go_struct! {
    /// Go's `Config`: what home-sync writes for log-ship. Its sources are the logs that
    /// belong to no app (appLogs in the home state); each app's own are in at-update's
    /// records (`registered`), which log-ship ships beside them. `None` is Go's nil
    /// slice, written as `null`.
    pub struct Config as "logship.Config" {
        pub pc: String = "pc" as "string",
        pub share: String = "share" as "string",
        pub sources: Option<Vec<Source>> = "sources" as "[]logship.Source",
    }
}
