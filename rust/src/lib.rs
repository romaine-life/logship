//! logship: what home-sync and log-ship share about the pile of app logs on the NAS.
//! `Source` and `Config`, which home-sync writes for log-ship as Go's `json.MarshalIndent`
//! wrote them, and `registered`, the logs each installed app declares in at-update's records,
//! with `expand` (HOMECFG-266). The shipper, its watcher and its status are log-ship's own
//! (LOGSHIP-2).

#[cfg(windows)]
mod sources;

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
