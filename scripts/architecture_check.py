#!/usr/bin/env python3
import re
import sys
from pathlib import Path


def violations(root: Path) -> list[str]:
    found: list[str] = []
    checks = (
        (
            root / "apps/server/internal/domain",
            "*.go",
            (r'"net/http"', r'"database/sql"', r'/internal/(httpapi|postgres|ops|store)"'),
            "server domain imports an outer layer",
        ),
        (
            root / "apps/server/internal/entity",
            "*.go",
            (r'/internal/(usecase|delivery|repository|gateway|config)', r'"github.com/gofiber/'),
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
