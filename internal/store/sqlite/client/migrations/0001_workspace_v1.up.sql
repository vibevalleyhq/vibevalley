CREATE TABLE IF NOT EXISTS "projects" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
    "path" TEXT NOT NULL UNIQUE,
    "name" TEXT NOT NULL,
    "position" INTEGER NOT NULL,
    "last_opened_ms" INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS "layouts" (
    "project_id" INTEGER PRIMARY KEY NOT NULL REFERENCES "projects"("id") ON DELETE CASCADE,
    "json" TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS "terminals" (
    "project_id" INTEGER NOT NULL REFERENCES "projects"("id") ON DELETE CASCADE,
    "id" TEXT NOT NULL,
    "ord" INTEGER NOT NULL,
    "cwd" TEXT NOT NULL,
    "title" TEXT,
    "scrollback" TEXT NOT NULL,
    PRIMARY KEY ("project_id", "id")
);
CREATE INDEX IF NOT EXISTS "terminals_project_ord" ON "terminals" ("project_id", "ord");
CREATE TABLE IF NOT EXISTS "settings" (
    "key" TEXT PRIMARY KEY NOT NULL,
    "value" TEXT NOT NULL
);
PRAGMA user_version = 1;
