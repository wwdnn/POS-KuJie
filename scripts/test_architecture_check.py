#!/usr/bin/env python3
import tempfile
import unittest
from pathlib import Path

from architecture_check import violations


class ArchitectureCheckTest(unittest.TestCase):
    def check(self, relative_path: str, source: str) -> list[str]:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            path = root / relative_path
            path.parent.mkdir(parents=True)
            path.write_text(source)
            return violations(root)

    def test_rejects_server_domain_importing_transport(self) -> None:
        found = self.check(
            "apps/server/internal/domain/order.go",
            'package domain\nimport "net/http"\n',
        )
        self.assertTrue(any("server domain" in item for item in found))

    def test_rejects_web_component_importing_api(self) -> None:
        found = self.check(
            "apps/web/src/components/customer/Menu.tsx",
            "import { api } from '@/lib/api';\n",
        )
        self.assertTrue(any("web component" in item for item in found))

    def test_rejects_android_domain_importing_framework(self) -> None:
        found = self.check(
            "apps/android/app/src/main/java/com/thekujie/pos/domain/Order.kt",
            "package com.thekujie.pos.domain\nimport android.content.Context\n",
        )
        self.assertTrue(any("Android domain" in item for item in found))

    def test_accepts_valid_boundaries(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            files = {
                "apps/server/internal/domain/order.go": 'package domain\nimport "time"\n',
                "apps/web/src/components/customer/Menu.tsx": "import { formatRupiah } from '@/lib/money';\n",
                "apps/android/app/src/main/java/com/thekujie/pos/domain/Order.kt": "package com.thekujie.pos.domain\n",
            }
            for relative_path, source in files.items():
                path = root / relative_path
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text(source)
            self.assertEqual([], violations(root))


if __name__ == "__main__":
    unittest.main()
