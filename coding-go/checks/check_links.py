"""Check relative links for the public project entry points without using the network."""
from pathlib import Path
import re
from urllib.parse import unquote

source = Path(__file__).resolve().parents[1]
root = source.parent
pages = [
    *sorted(root.glob("*.md")),
    *sorted((root / "docs").rglob("*.md")),
    *sorted(source.glob("*.md")),
    *sorted((source / "docs").rglob("*.md")),
]
checked = 0
missing = []
for page in pages:
    for link in re.findall(r"\]\(([^)\s]+)\)", page.read_text(encoding="utf8")):
        if link.startswith(("#", "https://", "http://", "mailto:")):
            continue
        target = (page.parent / unquote(link.split("#", 1)[0])).resolve()
        if not target.is_relative_to(root) or not target.exists():
            missing.append(f"{page.relative_to(root)} -> {link}")
        checked += 1
if missing:
    raise SystemExit("\n".join(missing))
print(f"Verified {checked} local link targets in {len(pages)} pages")
