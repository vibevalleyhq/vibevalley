use std::path::PathBuf;

use serde::Deserialize;
use tokio::io::AsyncWriteExt;
use vibevalley_mcp::ToolCallResult;

#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize, schemars::JsonSchema)]
#[serde(rename_all = "lowercase")]
pub enum ReadMode {
    Auto,
    Text,
    Image,
}

pub fn is_multimodal_image_mime(mime: &str) -> bool {
    matches!(
        mime.trim().to_ascii_lowercase().as_str(),
        "image/png" | "image/jpeg" | "image/jpg" | "image/webp" | "image/gif"
    )
}

pub fn image_dimensions(bytes: &[u8]) -> (Option<u32>, Option<u32>) {
    imagesize::blob_size(bytes).map_or((None, None), |s| {
        (u32::try_from(s.width).ok().filter(|&v| v > 0), u32::try_from(s.height).ok().filter(|&v| v > 0))
    })
}

pub async fn write_exported_file_async(dest: &str, bytes: &[u8]) -> Result<PathBuf, ToolCallResult> {
    let trimmed = dest.trim();
    if trimmed.is_empty() || trimmed.contains('\0') {
        return Err(ToolCallResult::error("exportToPath must be a non-empty valid file path"));
    }
    let target = PathBuf::from(trimmed);
    if target.components().any(|c| matches!(c, std::path::Component::ParentDir)) {
        return Err(ToolCallResult::error(format!(
            "invalid exportToPath '{trimmed}': '..' path traversal is not allowed"
        )));
    }
    let parent = target
        .parent()
        .filter(|p| !p.as_os_str().is_empty())
        .ok_or_else(|| ToolCallResult::error(format!("invalid exportToPath '{trimmed}': missing parent directory")))?;
    tokio::fs::create_dir_all(parent)
        .await
        .map_err(|e| ToolCallResult::error(format!("failed to create export directory {}: {e}", parent.display())))?;
    let tmp = parent.join(format!(".tmp-export-{}", uuid::Uuid::now_v7()));
    let write_res: std::io::Result<()> = async {
        let mut f = tokio::fs::OpenOptions::new().write(true).create_new(true).open(&tmp).await?;
        f.write_all(bytes).await?;
        f.sync_all().await?;
        tokio::fs::rename(&tmp, &target).await?;
        Ok(())
    }
    .await;
    if let Err(err) = write_res {
        let _ = tokio::fs::remove_file(&tmp).await;
        return Err(ToolCallResult::error(format!("failed to write exportToPath '{}': {err}", target.display())));
    }
    Ok(target)
}
