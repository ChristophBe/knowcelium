import ast
from pathlib import Path

import pytest
from knowcel_connector_sdk import cli
from knowcel_connector_sdk.scaffold import ScaffoldError, scaffold


def test_the_scaffold_writes_a_service_with_a_test_and_deployment_files(tmp_path: Path):
    target = scaffold(tmp_path, "my_wiki")
    assert target == tmp_path / "connectors" / "my_wiki"
    package = target / "src" / "knowcel_connector_my_wiki"
    assert (
        "class MyWikiConnector(Connector[MyWikiSettings])" in (package / "connector.py").read_text()
    )
    assert 'kind = "my_wiki"' in (package / "connector.py").read_text()
    assert "knowcel-connector-my-wiki" in (target / "pyproject.toml").read_text()
    assert "connector-my-wiki:" in (target / "compose.snippet.yaml").read_text()
    assert (
        "uv sync --frozen --no-dev --package knowcel-connector-my-wiki"
        in (target / "Dockerfile").read_text()
    )
    for source in [*package.glob("*.py"), target / "tests" / "test_connector.py"]:
        ast.parse(source.read_text())


@pytest.mark.parametrize("name", ["", "class", "Bad-Name", "1x", "a" * 33])
def test_the_scaffold_refuses_unusable_names(tmp_path: Path, name: str):
    with pytest.raises(ScaffoldError, match="not a usable name"):
        scaffold(tmp_path, name)


def test_the_scaffold_does_not_overwrite(tmp_path: Path):
    scaffold(tmp_path, "wiki")
    with pytest.raises(ScaffoldError, match="already exists"):
        scaffold(tmp_path, "wiki")


def test_cli_new(tmp_path: Path, capsys: pytest.CaptureFixture[str]):
    assert cli.main(["new", "wiki", "--root", str(tmp_path)]) == 0
    assert "created" in capsys.readouterr().out
    assert cli.main(["new", "wiki", "--root", str(tmp_path)]) == 1
    assert "already exists" in capsys.readouterr().err


def test_cli_check_reports_a_failure(capsys: pytest.CaptureFixture[str]):
    # nothing listens on this port
    code = cli.main(["check", "http://127.0.0.1:1", "--secret", "x"])
    assert code == 1
    assert "FAIL" in capsys.readouterr().err
