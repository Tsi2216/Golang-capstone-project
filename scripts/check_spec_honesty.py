#!/usr/bin/env python3
"""Verify Day 74 Swagger spec honesty:
1. Every /v1/... route registered in cmd/api/routes.go has a matching @Router annotation.
2. No documented @Router ghost exists in handlers or docs/swagger.json without a route in routes.go.
"""
import json
import re
import sys
from pathlib import Path

root = Path(__file__).resolve().parent.parent
routes_text = (root / "cmd" / "api" / "routes.go").read_text(encoding="utf-8")

# Match Go 1.22 mux patterns like "GET /v1/dishes/{id}"
route_matches = re.findall(r'"(GET|POST|PATCH|PUT|DELETE)\s+(/v1[^"]*)"', routes_text)
registered = {(method, path) for method, path in route_matches}

# Scan handler files for @Router annotations (relative to @BasePath /v1)
annotated = set()
for go_file in (root / "cmd" / "api").glob("*.go"):
    lines = go_file.read_text(encoding="utf-8").splitlines()
    for line in lines:
        m = re.search(r'@Router\s+(/\S+)\s+\[(\w+)\]', line)
        if m:
            path, method = m.group(1), m.group(2).upper()
            annotated.add((method, "/v1" + path))

swagger_path = root / "docs" / "swagger.json"
if not swagger_path.exists():
    print("FAIL: docs/swagger.json does not exist; run swag init")
    sys.exit(1)

spec = json.loads(swagger_path.read_text(encoding="utf-8"))
spec_routes = set()
for path, ops in spec.get("paths", {}).items():
    for method in ops:
        spec_routes.add((method.upper(), "/v1" + path))

missing_docs = registered - annotated
ghost_docs = annotated - registered
missing_spec = registered - spec_routes
ghost_spec = spec_routes - registered

ok = True
if missing_docs:
    print("FAIL: routes missing @Router annotation:", sorted(missing_docs))
    ok = False
if ghost_docs:
    print("FAIL: @Router annotations missing from routes.go:", sorted(ghost_docs))
    ok = False
if missing_spec:
    print("FAIL: routes missing from docs/swagger.json:", sorted(missing_spec))
    ok = False
if ghost_spec:
    print("FAIL: ghost paths in docs/swagger.json:", sorted(ghost_spec))
    ok = False

if not ok:
    sys.exit(1)

print(f"PASS: all {len(registered)} /v1 routes match @Router annotations and docs/swagger.json cleanly")
