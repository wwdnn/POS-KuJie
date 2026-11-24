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
            "apps/server/internal/entity/order.go",
            'package entity\nimport "net/http"\n',
        )
        self.assertTrue(any("server entity" in item for item in found))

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

    def test_rejects_new_server_layer_violations(self) -> None:
        cases = {
            "apps/server/internal/entity/x_entity.go": 'package entity\nimport "github.com/thekujie/server/internal/usecase"\n',
            "apps/server/internal/model/x_model.go": 'package model\nimport "github.com/gofiber/fiber/v2"\n',
            "apps/server/internal/usecase/x_usecase.go": 'package usecase\nimport "github.com/gofiber/fiber/v2"\n',
            "apps/server/internal/delivery/http/x_controller.go": 'package http\nimport "gorm.io/gorm"\n',
            "apps/server/internal/repository/x_repository.go": 'package repository\nfunc f(db any){ db.Begin() }\n',
        }
        for path, source in cases.items():
            with self.subTest(path=path):
                self.assertTrue(self.check(path, source), path)

    def test_accepts_new_server_layers(self) -> None:
        for path, source in {
            "apps/server/internal/usecase/x_usecase.go": 'package usecase\nimport "gorm.io/gorm"\n',
            "apps/server/internal/delivery/http/x_controller.go": 'package http\nimport "github.com/gofiber/fiber/v2"\n',
            "apps/server/internal/repository/x_repository.go": 'package repository\nimport "gorm.io/gorm"\n',
        }.items():
            with self.subTest(path=path):
                self.assertEqual(self.check(path, source), [])

    def test_accepts_valid_boundaries(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            files = {
                "apps/server/internal/entity/order.go": 'package entity\nimport "time"\n',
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
