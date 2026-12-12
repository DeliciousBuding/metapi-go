"""Offline release-gate tests; never contact GHCR, GitHub, or a Docker daemon."""
import copy
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import maintenance_image as gate


def fixture_git(directory, *args):
    env = os.environ.copy()
    for name in ("GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_IMPLICIT_WORK_TREE",
                 "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_SHALLOW_FILE", "GIT_PREFIX"):
        env.pop(name, None)
    return subprocess.check_output(
        ("git", "-C", str(directory), "-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false",
         "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", *args),
        env=env,
    )


class MaintenanceTests(unittest.TestCase):
    def test_event_requires_the_trusted_master_workflow(self):
        env = {
            "GITHUB_REPOSITORY": gate.REPO,
            "GITHUB_EVENT_NAME": "workflow_dispatch",
            "GITHUB_REF": "refs/heads/master",
            "GITHUB_WORKFLOW_REF": f"{gate.REPO}/.github/workflows/main.yml@refs/heads/master",
        }
        gate.verify_dispatch(env)
        for key, value in (
            ("GITHUB_REPOSITORY", "someone/metapi-go"),
            ("GITHUB_EVENT_NAME", "push"),
            ("GITHUB_REF", "refs/tags/v0.29.5"),
            ("GITHUB_REF", "refs/heads/" + gate.MAINTENANCE),
            ("GITHUB_WORKFLOW_REF", f"{gate.REPO}/.github/workflows/nightly.yml@refs/heads/master"),
        ):
            with self.subTest(key=key, value=value), self.assertRaises(ValueError):
                gate.verify_dispatch(dict(env, **{key: value}))

    def test_fixture_git_does_not_use_an_inherited_repository_or_index(self):
        with tempfile.TemporaryDirectory() as temp:
            local = Path(temp, "local")
            foreign = Path(temp, "unrelated")
            local.mkdir()
            foreign.mkdir()
            fixture_git(local, "init", "-q")
            fixture_git(foreign, "init", "-q")
            (foreign / "sentinel").write_text("outside the fixture\n")
            external_index = Path(temp, "unrelated-index")
            initial_head = (foreign / ".git/HEAD").read_bytes()
            with patch.dict(os.environ, {
                "GIT_DIR": str(foreign / ".git"), "GIT_WORK_TREE": str(foreign),
                "GIT_INDEX_FILE": str(external_index),
            }):
                # The first check is read-only so a regression fails before any write.
                seen = fixture_git(local, "rev-parse", "--absolute-git-dir").decode().strip()
                self.assertEqual(Path(seen), local / ".git")
                (local / "entry").write_text("inside the fixture\n")
                fixture_git(local, "add", "entry")
                fixture_git(local, "commit", "-qm", "fixture content")
            self.assertFalse(external_index.exists())
            self.assertEqual((foreign / ".git/HEAD").read_bytes(), initial_head)
            self.assertEqual(fixture_git(foreign, "status", "--porcelain"), b"?? sentinel\n")

    def test_immutable_source_pins_on_real_git_objects(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)

            def git(*args):
                return fixture_git(root, *args)

            def commit(message):
                git("add", "--all")
                git("commit", "-qm", message)
                sha, tree = git("rev-parse", "HEAD", "HEAD^{tree}").decode().splitlines()
                (root / ".git/FETCH_HEAD").write_text(sha + "\n")
                return sha, tree

            git("init", "-q")
            for name, (old, _) in gate.PINS.items():
                (root / name).write_bytes(old + b"\n")
            (root / "app.go").write_text("package fixture\n")
            parent, _ = commit("base")
            for name, (_, new) in gate.PINS.items():
                (root / name).write_bytes(new + b"\n")
            head, tree = commit("three exact replacements")
            gate.verify_source(git, head, parent, tree)
            with self.assertRaisesRegex(ValueError, "reviewed head"):
                gate.verify_source(git, parent, parent, tree)
            with self.assertRaisesRegex(ValueError, "sole deployed parent"):
                gate.verify_source(git, head, head, tree)
            with self.assertRaisesRegex(ValueError, "source tree"):
                gate.verify_source(git, head, parent, parent)

            for name, data, message in (
                ("app.go", b"package another\n", "exactly the three"),
                ("go.mod", gate.PINS["go.mod"][1] + b"\n// extra\n", "unexpected bytes"),
            ):
                with self.subTest(name=name):
                    git("reset", "--hard", head)
                    (root / name).write_bytes(data)
                    git("add", "--all")
                    git("commit", "--amend", "--no-edit", "-q")
                    wrong, wrong_tree = git("rev-parse", "HEAD", "HEAD^{tree}").decode().splitlines()
                    (root / ".git/FETCH_HEAD").write_text(wrong + "\n")
                    with self.assertRaisesRegex(ValueError, message):
                        gate.verify_source(git, wrong, parent, wrong_tree)

    def test_legacy_full_gate_needs_exact_ref_and_executed_evidence(self):
        run = {
            "event": "workflow_dispatch", "head_branch": gate.MAINTENANCE, "head_sha": gate.HEAD,
            "head_repository": {"full_name": gate.REPO}, "path": ".github/workflows/main.yml",
            "status": "completed", "conclusion": "success",
        }
        jobs = [{"name": name, "conclusion": "success"} for name in
                ("docker-build", "a11y", "test-pg", "test-sqlite", "test-e2e")]
        jobs[0]["steps"] = [{"name": name, "conclusion": "success"} for name in
                           ("Require successful prerequisites", "Build Docker image", "Smoke Docker image")]
        jobs.append({"name": "docker-push (arm64)", "conclusion": "skipped"})
        self.assertTrue(gate.validated_run(run, jobs))
        for key, val in (("head_branch", "master"), ("head_sha", gate.PARENT),
                         ("event", "push"), ("path", ".github/workflows/nightly.yml")):
            with self.subTest(key=key):
                self.assertFalse(gate.validated_run(dict(run, **{key: val}), jobs))
        for i in range(len(jobs)):
            wrong = copy.deepcopy(jobs)
            wrong[i]["conclusion"] = "skipped" if i < len(jobs)-1 else "success"
            self.assertFalse(gate.validated_run(run, wrong))
        wrong = copy.deepcopy(jobs)
        wrong[0]["steps"].pop()
        self.assertFalse(gate.validated_run(run, wrong))


    def test_real_selector_refuses_unprotected_moved_or_unvalidated_candidate(self):
        environment = {
            "GITHUB_REPOSITORY": gate.REPO, "GITHUB_EVENT_NAME": "workflow_dispatch",
            "GITHUB_REF": "refs/heads/master", "GITHUB_SHA": "a" * 40,
            "GITHUB_WORKFLOW_REF": f"{gate.REPO}/.github/workflows/main.yml@refs/heads/master",
            "BUN_VERSION": "1.4.4", "BUN_DIGEST": "sha256:" + "a" * 64,
        }
        branch = {"name": gate.MAINTENANCE, "protected": True, "commit": {"sha": gate.HEAD}}
        proof = {"id": 12, "event": "workflow_dispatch", "head_branch": gate.MAINTENANCE,
                 "head_sha": gate.HEAD, "head_repository": {"full_name": gate.REPO},
                 "path": ".github/workflows/main.yml", "status": "completed", "conclusion": "success"}
        jobs = [{"name": name, "conclusion": "success"} for name in
                ("docker-build", "a11y", "test-pg", "test-sqlite", "test-e2e")]
        jobs[0]["steps"] = [{"name": name, "conclusion": "success"} for name in
                           ("Require successful prerequisites", "Build Docker image", "Smoke Docker image")]
        good_jobs = {"total_count": len(jobs), "jobs": jobs}

        def run(temp, remote_branch, runs, proof_jobs, workflow_vars=environment):
            output = Path(temp, "step-output")
            output.unlink(missing_ok=True)

            def command(args, timeout):
                match args:
                    case ("git", "rev-parse", "HEAD"):
                        return environment["GITHUB_SHA"].encode()
                    case ("git", "remote", "get-url", "origin"):
                        return f"https://github.com/{gate.REPO}".encode()
                    case ("git", "show", revision):
                        self.assertEqual(revision, f"{gate.HEAD}:Dockerfile")
                        return (f"ARG BUN_VERSION={environment['BUN_VERSION']}\n"
                                f"ARG BUN_DIGEST={environment['BUN_DIGEST']}\n").encode()
                    case ("git", "fetch", "--no-tags", "origin", ref):
                        self.assertEqual(ref, f"refs/heads/{gate.MAINTENANCE}")
                        return b""
                    case ("gh", "api", "--method", "GET", path, *params) if "/branches/" in path:
                        return json.dumps(remote_branch).encode()
                    case ("gh", "api", "--method", "GET", path, *params) if path.endswith("/main.yml/runs"):
                        self.assertIn(f"head_sha={gate.HEAD}", params)
                        self.assertIn(f"branch={gate.MAINTENANCE}", params)
                        return json.dumps({"workflow_runs": runs}).encode()
                    case ("gh", "api", "--method", "GET", path, *params) if path.endswith("/runs/12/jobs"):
                        return json.dumps(proof_jobs).encode()
                    case _:
                        self.fail(f"unexpected selector command: {args}")

            with patch.dict(os.environ, dict(workflow_vars, GITHUB_OUTPUT=str(output))), \
                 patch.object(gate.sys, "argv", ["maintenance_image.py"]), \
                 patch.object(gate.subprocess, "check_output", command), \
                 patch.object(gate, "verify_source") as source:
                if remote_branch != branch or not runs or proof_jobs != good_jobs or workflow_vars != environment:
                    with self.assertRaises(ValueError):
                        gate.main()
                    self.assertFalse(output.exists())
                else:
                    gate.main()
                    self.assertEqual(output.read_text(), f"source={gate.HEAD}\ngo_version={gate.VERSION}\n")
                    self.assertEqual(source.call_args.args[1:], (gate.HEAD, gate.PARENT, gate.TREE))

        with tempfile.TemporaryDirectory() as temp:
            run(temp, branch, [proof], good_jobs)
            run(temp, dict(branch, protected=False), [proof], good_jobs)
            run(temp, dict(branch, commit={"sha": gate.PARENT}), [proof], good_jobs)
            run(temp, branch, [], good_jobs)
            run(temp, branch, [proof], {"total_count": 6, "jobs": jobs})
            run(temp, branch, [proof], good_jobs, dict(environment, BUN_VERSION="1.4.5"))


class PublicationShellTests(unittest.TestCase):
    workflow = (Path(__file__).resolve().parent.parent / ".github/workflows/main.yml").read_text()
    candidate_tag = "hotfix-go1.27.5-" + gate.HEAD[:12]

    def shell(self, job, env, prelude):
        body = self.workflow.split(f"\n  {job}:\n", 1)[1]
        match = re.search(r"(?m)^        run: \|\n((?:^ {10}.*\n|^\n)+)", body)
        self.assertIsNotNone(match, f"missing actual shell entrypoint for {job}")
        step = "\n".join(line[10:] for line in match[1].splitlines())
        return subprocess.run(("bash", "-c", prelude + "\n" + step),
                              env={**os.environ, **env}, capture_output=True, text=True, check=False)

    def test_prepare_keeps_normal_tags_but_maintenance_has_no_default_aliases(self):
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp, "output")
            env = {
                "GITHUB_OUTPUT": str(output), "GITHUB_STEP_SUMMARY": str(Path(tmp, "summary")),
                "GITHUB_SHA": "a" * 40, "GITHUB_REF_NAME": "master", "IMAGE_NAME": "ghcr.io/example/fixture",
                "GITHUB_REF": "refs/heads/master", "MAINTENANCE_REQUEST": "true",
                "SOURCE": gate.HEAD, "GO_VERSION": gate.VERSION, "REGISTRY_CODE": "404",
            }
            curl = """curl() {
              if [[ "$*" == *ghcr.io/token* ]]; then echo '{"token":"fixture"}';
              else printf '%s' "$REGISTRY_CODE"; fi
            }"""
            p = self.shell("docker-prepare", env, curl)
            self.assertEqual(p.returncode, 0, p.stderr)
            self.assertIn(f"tags<<EOF\n{self.candidate_tag}\nEOF", output.read_text())
            self.assertIn(f"build_prefix={self.candidate_tag}-build", output.read_text())
            for overrides in (
                {"GITHUB_REF": f"refs/heads/{gate.MAINTENANCE}"}, {"GITHUB_REF": "refs/tags/v0.29.5"},
                {"SOURCE": ""}, {"SOURCE": gate.HEAD[:7]}, {"GO_VERSION": ""},
                {"GO_VERSION": "edge"}, {"REGISTRY_CODE": "200"},
            ):
                with self.subTest(overrides=overrides):
                    output.unlink(missing_ok=True)
                    self.assertNotEqual(self.shell("docker-prepare", dict(env, **overrides), curl).returncode, 0)
                    self.assertFalse(output.exists())
            p = self.shell("docker-prepare", dict(env, MAINTENANCE_REQUEST="false", SOURCE="", GO_VERSION=""), curl)
            self.assertEqual(p.returncode, 0, p.stderr)
            self.assertIn("tags<<EOF\nedge\nsha-aaaaaaa\nEOF", output.read_text())
            output.unlink()
            p = self.shell("docker-prepare", dict(env, MAINTENANCE_REQUEST="false", SOURCE="", GO_VERSION="",
                                                 GITHUB_REF="refs/tags/v0.29.5", GITHUB_REF_NAME="v0.29.5"), curl)
            self.assertEqual(p.returncode, 0, p.stderr)
            self.assertIn("tags<<EOF\nv0.29.5\n0.29.5\n0.29\nlatest\nEOF", output.read_text())

    def test_manifest_rejects_moved_or_default_tags_before_any_registry_command(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            digests = directory / "image-digests"
            digests.mkdir()
            for name in ("arm64", "amd64"):
                (digests / f"{name}.txt").write_text("sha256:" + "a" * 64)
            calls = directory / "calls"
            env = {
                "RUNNER_TEMP": tmp, "GITHUB_OUTPUT": str(directory / "output"),
                "GITHUB_STEP_SUMMARY": str(directory / "summary"), "IMAGE_NAME": "ghcr.io/example/fixture",
                "MAINTENANCE_REQUEST": "true", "GITHUB_REF": "refs/heads/master",
                "EXPECTED_SOURCE": gate.HEAD, "EXPECTED_GO": gate.VERSION, "CALLS": str(calls),
                "FIXTURE_DIGEST": "sha256:" + "b" * 64,
            }
            docker = """docker() {
                printf '%s\\n' "$*" >> "$CALLS"
                if [[ "$3" == inspect ]]; then
                    printf 'Digest: %s\\nPlatform: linux/amd64\\nPlatform: linux/arm64\\nPlatform: unknown/unknown\\n' "$FIXTURE_DIGEST"
                fi
            }"""
            for tag in ("edge", "latest", "v0.29.5", self.candidate_tag + "\nedge", ""):
                with self.subTest(tag=tag):
                    p = self.shell("docker-manifest", dict(env, BASE_TAGS=tag), docker)
                    self.assertNotEqual(p.returncode, 0, p.stderr)
                    self.assertFalse(calls.exists())
            p = self.shell("docker-manifest", dict(env, BASE_TAGS=self.candidate_tag), docker)
            self.assertEqual(p.returncode, 0, p.stderr)
            self.assertEqual(len(calls.read_text().splitlines()), 2)
            self.assertIn("ghcr.io/example/fixture:" + self.candidate_tag, calls.read_text())


if __name__ == "__main__":
    unittest.main()
