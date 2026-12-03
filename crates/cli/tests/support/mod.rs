#![allow(dead_code)]

use std::path::Path;
use std::process::Command;

use serde_json::Value;

pub struct Ran {
    pub code: i32,
    pub out: String,
    pub raw_out: Vec<u8>,
    pub stderr: String,
    pub failure: Option<Value>,
}

impl Ran {
    pub fn tag(&self) -> &str {
        self.failure.as_ref().and_then(|f| f["error"]["tag"].as_str()).unwrap_or("")
    }

    pub fn json(&self) -> Value {
        serde_json::from_str(&self.out).unwrap_or_else(|e| panic!("invalid JSON stdout: {e}\nstdout: {}\nstderr: {}", self.out, self.stderr))
    }
}

pub fn cli(home: &Path, args: &[&str], env: &[(&str, &str)]) -> Ran {
    let output = Command::new(env!("CARGO_BIN_EXE_vibevalley"))
        .args(args)
        .env("VIBEVALLEY_HOME", home)
        .env_remove("VIBEVALLEY_SERVER")
        .env_remove("VIBEVALLEY_REMOTE_TOKEN")
        .env_remove("VIBEVALLEY_TOKEN")
        .env_remove("DEEPSEEK_API_KEY")
        .envs(env.iter().copied())
        .output()
        .unwrap();
    let stderr = String::from_utf8_lossy(&output.stderr).to_string();
    Ran {
        code: output.status.code().unwrap_or(-1),
        out: String::from_utf8_lossy(&output.stdout).trim_end().to_string(),
        raw_out: output.stdout,
        failure: stderr.lines().last().and_then(|l| serde_json::from_str(l).ok()),
        stderr,
    }
}
