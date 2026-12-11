use std::{env, fs, path::Path};

fn main() {
    let root = Path::new("../..");
    let migrations = root.join("database/migrations");
    let queries = root.join("database/queries");
    let frontend = root.join("frontend/dist");
    for input in [&migrations, &queries, &frontend] {
        println!("cargo:rerun-if-changed={}", input.display());
    }
    assert!(
        frontend.join("index.html").is_file(),
        "build the shared frontend with npm --prefix frontend run build"
    );

    let mut files: Vec<_> = fs::read_dir(migrations)
        .unwrap()
        .map(|entry| entry.unwrap().path())
        .filter(|path| path.extension().is_some_and(|ext| ext == "sql"))
        .collect();
    files.sort();
    let mut shared = String::from("pub const MIGRATIONS: &[(i64, &str)] = &[\n");
    for path in files {
        let file = path.file_name().unwrap().to_str().unwrap();
        let version: i64 = file.split_once('_').unwrap().0.parse().unwrap();
        let text = fs::read_to_string(&path).unwrap();
        let (up, _) = text
            .split_once("-- +goose Down")
            .expect("missing Down section");
        let up = up
            .trim_start()
            .strip_prefix("-- +goose Up")
            .expect("missing Up section");
        assert!(
            !up.contains("-- +goose"),
            "unsupported migration directive in {file}"
        );
        shared.push_str(&format!("    ({version}, {up:?}),\n"));
    }
    shared.push_str("];\n");

    for file in ["identity.sql", "auth_audit.sql"] {
        let text = fs::read_to_string(queries.join(file)).unwrap();
        for query in text.split("-- name: ").skip(1) {
            let (header, body) = query.split_once('\n').expect("missing query body");
            let name = header
                .split_whitespace()
                .next()
                .expect("missing query name");
            let mut identifier = String::new();
            for (index, ch) in name.chars().enumerate() {
                if index > 0 && ch.is_ascii_uppercase() {
                    identifier.push('_');
                }
                identifier.push(ch.to_ascii_uppercase());
            }
            let query = sqlite_parameters(body.trim(), name);
            shared.push_str(&format!("pub const {identifier}: &str = {query:?};\n"));
        }
    }
    let out = env::var_os("OUT_DIR").unwrap();
    fs::write(Path::new(&out).join("shared_sql.rs"), shared).unwrap();
}

// sqlc's named arguments encode type information for Go. SQLite's native named
// bindings carry the same values for Rust, with the original casts preserved.
fn sqlite_parameters(sql: &str, query: &str) -> String {
    let normalized = sql.replace("sqlc.narg(", "sqlc.arg(");
    let mut parts = normalized.split("sqlc.arg(");
    let mut output = parts.next().unwrap().to_owned();
    for part in parts {
        let (name, rest) = part.split_once(')').expect("invalid sqlc argument");
        assert!(
            !name.is_empty()
                && name
                    .bytes()
                    .all(|ch| ch.is_ascii_alphanumeric() || ch == b'_'),
            "invalid parameter in {query}"
        );
        output.push(':');
        output.push_str(name);
        output.push_str(rest);
    }
    assert!(
        !output.contains("sqlc."),
        "unsupported sqlc syntax in {query}"
    );
    output
}
