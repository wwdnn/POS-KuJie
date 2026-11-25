#!/usr/bin/env python3
import re
import sys
from pathlib import Path


def violations(root: Path) -> list[str]:
    found: list[str] = []
    checks = (
        (
            root / "apps/server/internal/entity",
            "*.go",
            (r'/internal/(usecase|delivery|repository|gateway|config)', r'"github.com/gofiber/', r'"net/http"', r'"database/sql"'),
            "server entity imports an outer layer",
        ),
        (
            root / "apps/server/internal/model",
            "*.go",
            (r'/internal/(usecase|delivery|repository|gateway|config)', r'"github.com/gofiber/'),
            "server model imports an outer layer",
        ),
        (
            root / "apps/server/internal/usecase",
            "*.go",
            (r'"github.com/gofiber/', r'/internal/delivery'),
            "server usecase imports fiber or delivery",
        ),
        (
            root / "apps/server/internal/delivery",
            "*.go",
            (r'"gorm.io/', r'/internal/repository"'),
            "server delivery accesses gorm or repository",
        ),
        (
            root / "apps/server/internal/repository",
            "*.go",
            (r'\.Begin\(', r'\.Transaction\(', r'/internal/(usecase|delivery)'),
            "server repository opens a transaction or imports an outer layer",
        ),
        (
            root / "apps/web/src/components",
            "*.tsx",
            (r"import\s*\{[^}]*\bapi\b[^}]*\}\s*from\s*['\"]@/lib/api['\"]", r"\bfetch\s*\(", r"\bsessionStorage\b"),
            "web component accesses transport or persistence",
        ),
        (
            root / "apps/android/app/src/main/java/com/thekujie/pos/domain",
            "*.kt",
            (r"^import android\.", r"^import androidx\.", r"^import org\.json\.", r"^import java\.net\."),
            "Android domain imports a framework or I/O adapter",
        ),
    )
    for directory, pattern, forbidden, message in checks:
        if not directory.exists():
            continue
        for path in directory.rglob(pattern):
            source = path.read_text()
            for expression in forbidden:
                if re.search(expression, source, re.MULTILINE):
                    found.append(f"{path.relative_to(root)}: {message}: {expression}")
    found += tidiness(root)
    return found


def tidiness(root: Path) -> list[str]:
    found = []
    server = root / "apps/server"
    if not server.exists():
        return found
    for path in server.rglob("*.go"):
        lines = path.read_text().split("\n")
        code = [line for line in lines if line.strip()]
        comments = sum(1 for line in code if line.lstrip().startswith("//") or " // " in line)
        limit = 0.03 if path.name.endswith("_test.go") else 0.025
        if code and comments > max(2, limit * len(code)):
            found.append(f"{path.relative_to(root)}: too many comments ({comments}/{len(code)})")
        run, in_raw = 0, False
        for number, line in enumerate(lines, 1):
            if line.count("`") % 2:
                in_raw = not in_raw
            run = run + 1 if line.strip() and not in_raw else 0
            if run == 41:
                found.append(f"{path.relative_to(root)}:{number}: more than 40 lines without a blank line")
    return found


def main() -> int:
    root = Path(__file__).resolve().parent.parent
    found = violations(root)
    if found:
        print("\n".join(found))
        return 1
    print("architecture boundaries: ok")
    return 0


if __name__ == "__main__":
    sys.exit(main())
