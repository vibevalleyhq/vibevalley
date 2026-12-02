//! `library list|add|delete`.

use clap::{ArgGroup, Subcommand};
use vibevalley_protocol::{
    LibraryAddRequest, LibraryFileKind, LibraryItem, LibraryItemDeleteInput, LibraryListRequest, LibraryOrigin, LibraryOriginKind, LibrarySort, ops,
};

use crate::client::{Client, Done};
use crate::output::{line, list_op, mutate_msg, mutate_op, subcommand_group};

subcommand_group!(LibraryCmd => LibraryAction);

#[derive(Debug, Subcommand)]
pub enum LibraryAction {
    /// List media library items
    #[command(after_help = "Examples:\n  vibevalley library list\n  vibevalley library list --type image --sort name")]
    List {
        /// Filter by item origin
        #[arg(long, value_enum)]
        origin: Option<LibraryOriginKind>,
        /// Filter by file type
        #[arg(long = "type", value_enum)]
        file_type: Option<LibraryFileKind>,
        /// Filter by filename substring
        #[arg(long)]
        text: Option<String>,
        /// Sort order
        #[arg(long, value_enum)]
        sort: Option<LibrarySort>,
    },
    /// Add an attachment, URL, or local file path to the library
    #[command(
        group = ArgGroup::new("source").required(true).multiple(false),
        after_help = "Examples:\n  vibevalley library add --attachment <sha256> --name hero.png\n  vibevalley library add --path ./banner.png"
    )]
    Add {
        /// Existing attachment id
        #[arg(long, group = "source")]
        attachment: Option<String>,
        /// Remote URL to fetch
        #[arg(long, group = "source")]
        url: Option<String>,
        /// Local file path to import
        #[arg(long, group = "source")]
        path: Option<String>,
        /// Display name override
        #[arg(long)]
        name: Option<String>,
    },
    /// Remove an item from the library
    #[command(after_help = "Examples:\n  vibevalley library delete <id> --dry-run")]
    Delete {
        /// Library item (attachment) id
        id: String,
    },
}

fn origin_tag(origin: &LibraryOrigin) -> &'static str {
    match origin {
        LibraryOrigin::Generated { .. } => "generated",
        LibraryOrigin::Uploaded { .. } => "uploaded",
        LibraryOrigin::Fetched { .. } => "fetched",
    }
}

fn item_line(item: &LibraryItem) -> String {
    line(&[
        &item.attachment.id,
        &item.attachment.name,
        &item.attachment.r#type,
        origin_tag(&item.origin),
        &format!("{}B", item.attachment.size),
    ])
}

pub async fn run(client: &Client, cmd: LibraryCmd) -> Done {
    match cmd.action {
        LibraryAction::List { origin, file_type, text, sort } => {
            let req = LibraryListRequest {
                origin,
                r#type: file_type,
                text,
                sort,
            };
            list_op::<ops::LibraryItemList, _>(client, &req, "", item_line).await
        }
        LibraryAction::Add { attachment, url, path, name } => {
            mutate_op::<ops::LibraryItemAdd>(client, "library add", &LibraryAddRequest { attachment, url, path, name }, item_line).await
        }
        LibraryAction::Delete { id } => {
            let msg = format!("deleted {id}");
            mutate_msg::<ops::LibraryItemDelete>(client, "library delete", &LibraryItemDeleteInput { id }, msg).await
        }
    }
}
