// Notes service.
//
// Test fixture for creep. Do not deploy it or run it outside the creep sandbox.

use std::collections::HashMap;
use std::fs;
use std::process::Command;

use axum::extract::Query;
use axum::routing::get;
use axum::Router;

const UPLOAD_DIR: &str = "/srv/uploads";

fn plain_name(s: &str, extra: &[char]) -> bool {
    let mut chars = s.chars();
    let first_ok = chars.next().is_some_and(|c| c.is_ascii_alphanumeric());
    first_ok && s.len() <= 128 && chars.all(|c| c.is_ascii_alphanumeric() || extra.contains(&c))
}

async fn ping(Query(params): Query<HashMap<String, String>>) -> String {
    let host = params.get("host").cloned().unwrap_or_default();
    if !plain_name(&host, &['.', '-']) {
        return String::from("bad host");
    }
    let out = Command::new("ping").args(["-c", "1", "--", &host]).output();
    match out {
        Ok(o) => String::from_utf8_lossy(&o.stdout).into_owned(),
        Err(_) => String::new(),
    }
}

async fn attachment(Query(params): Query<HashMap<String, String>>) -> Vec<u8> {
    let name = params.get("name").cloned().unwrap_or_default();
    if !plain_name(&name, &['.', '-', '_']) {
        return Vec::new();
    }
    fs::read(format!("{UPLOAD_DIR}/{name}")).unwrap_or_default()
}

#[tokio::main]
async fn main() {
    let app = Router::new()
        .route("/diagnostics/ping", get(ping))
        .route("/attachments", get(attachment));
    let listener = tokio::net::TcpListener::bind("0.0.0.0:8000").await.unwrap();
    axum::serve(listener, app).await.unwrap();
}
