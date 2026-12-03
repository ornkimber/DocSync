"""Read-only QA canary scan. Input is passed on stdin, never argv or logs.

Browser profile directories are deliberately excluded: Chrome legitimately owns
the synthetic test session. Output reports locations/counts, never matched data.
"""
import json
import pathlib
import sqlite3
import sys

request = json.load(sys.stdin)
home = pathlib.Path(request["home"]).resolve()
canaries = request["canaries"]
hits = []
cells = 0
files = 0
connection = sqlite3.connect((home / "data" / "docsync.db").as_uri() + "?mode=ro", uri=True)
try:
    tables = connection.execute("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'").fetchall()
    for (table,) in tables:
        escaped = '"' + table.replace('"', '""') + '"'
        cursor = connection.execute("SELECT * FROM " + escaped)
        names = [column[0] for column in cursor.description]
        for row in cursor:
            for name, value in zip(names, row):
                if isinstance(value, bytes):
                    value = value.decode("utf-8", errors="ignore")
                if isinstance(value, str):
                    cells += 1
                    if any(canary in value for canary in canaries):
                        hits.append({"table": table, "column": name})
finally:
    connection.close()
for folder in (home / "library", home / "logs"):
    if folder.exists():
        for filename in folder.rglob("*"):
            if filename.is_file():
                files += 1
                value = filename.read_bytes()
                if any(canary.encode() in value for canary in canaries):
                    hits.append({"file": str(filename.relative_to(home))})
print(json.dumps({"logical_cells_checked": cells, "files_checked": files, "hits": hits}))
sys.exit(1 if hits else 0)
