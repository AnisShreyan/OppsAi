"""Check the checked-in JSON-compatible contracts against their Go entry points."""

import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
openapi = json.loads((ROOT / "contracts/openapi.yaml").read_text())
config = json.loads((ROOT / "contracts/config.schema.json").read_text())
api_code = (ROOT / "implementations/go/internal/api/api.go").read_text()
config_code = (ROOT / "implementations/go/internal/config/config.go").read_text()

routes = set(re.findall(r'mux.Handle\("(/api/v1/[^"]+)", route\(http.Method(Get|Post),', api_code))
assert routes == {
    (path, method.title())
    for path, methods in openapi["paths"].items()
    for method in methods
}
assert set(config["properties"]) == set(re.findall(r'env\("(OPPS_[A-Z_]+)"', config_code))
assert openapi["openapi"] == "3.1.0"
assert len({operation["operationId"] for operations in openapi["paths"].values()
            for operation in operations.values()}) == len(routes)


def check_references(value):
    if isinstance(value, dict):
        if "$ref" in value:
            ref = value["$ref"]
            assert ref.startswith("#/components/")
            target = openapi
            for part in ref[2:].split("/"):
                target = target[part]
        for child in value.values():
            check_references(child)
    elif isinstance(value, list):
        for child in value:
            check_references(child)


check_references(openapi)
print(f"Contract checks passed for {len(routes)} operations and {len(config['properties'])} settings.")
