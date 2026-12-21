"""Fail-closed source selector for the reviewed maintenance image, not a ref input."""
import json
import os
import subprocess
import sys
from urllib.parse import quote

REPO = "DeliciousBuding/metapi-go"
MAINTENANCE = "maintenance/go-1.27.5-backport"
HEAD = "5c1b618d148af1fc37168c24fce3ca399010efb4"
PARENT = "17638f2bcc36afb9ce1b456ce5d1ee3493d81122"
TREE = "0eda7e71cf3f410db1cf319ab669562d78bb84ba"
VERSION = "go1.27.5"
PINS = {
    ".mise.toml": (b'go = "1.27.4"', b'go = "1.27.5"'),
    "Dockerfile": (
        b"FROM golang:1.27.4-alpine@sha256:0a5f7fe796599ff487605987432e7619ae45beeb2fba4c2ce0b907879932aebf AS build",
        b"FROM golang:1.27.5-alpine3.24@sha256:73ccbb50bd7aee45389a12248d61e76f144a841429551fd6208201b535b09868 AS build",
    ),
    "go.mod": (b"go 1.27.4", b"go 1.27.5"),
}


def require(condition, message):
    if not condition:
        raise ValueError(message)


def verify_dispatch(env):
    require(
        env.get("GITHUB_REPOSITORY") == REPO
        and env.get("GITHUB_EVENT_NAME") == "workflow_dispatch"
        and env.get("GITHUB_REF") == "refs/heads/master"
        and env.get("GITHUB_WORKFLOW_REF") == f"{REPO}/.github/workflows/main.yml@refs/heads/master",
        "maintenance publication requires the repository's trusted master workflow",
    )


def verify_source(git, head, parent, tree):
    require(git("rev-parse", "FETCH_HEAD").strip() == head.encode(), "maintenance ref is not at reviewed head")
    require(
        git("rev-list", "--parents", "-n", "1", head).split() == [head.encode(), parent.encode()],
        "maintenance source does not have the sole deployed parent",
    )
    require(git("rev-parse", head + "^{tree}").strip() == tree.encode(), "maintenance source tree changed")
    changed = git("diff-tree", "--no-commit-id", "--name-status", "--no-renames", "-r", parent, head)
    expected = [b"M\t" + name.encode() for name in sorted(PINS)]
    require(sorted(changed.splitlines()) == expected, "maintenance diff must modify exactly the three toolchain files")
    for name, (before, after) in PINS.items():
        for revision in (parent, head):
            require(git("ls-tree", revision, "--", name).split()[:2] == [b"100644", b"blob"],
                    f"unexpected file type or mode in {name}")
        old = git("show", f"{parent}:{name}")
        new = git("show", f"{head}:{name}")
        require(
            old.count(before + b"\n") == 1 and new == old.replace(before + b"\n", after + b"\n", 1),
            f"unexpected bytes outside reviewed Go pin in {name}",
        )


def validated_run(run, jobs):
    if not (
        run["event"] == "workflow_dispatch"
        and run["head_branch"] == MAINTENANCE
        and run["head_sha"] == HEAD
        and run["head_repository"]["full_name"] == REPO
        and run["path"] == ".github/workflows/main.yml"
        and run["status"] == "completed"
        and run["conclusion"] == "success"
    ):
        return False

    def succeeded(items, name):
        found = [item for item in items if item["name"] == name]
        return len(found) == 1 and found[0]["conclusion"] == "success"

    if not all(succeeded(jobs, name) for name in ("docker-build", "a11y", "test-pg", "test-sqlite", "test-e2e")):
        return False
    smoke = next(job["steps"] for job in jobs if job["name"] == "docker-build")
    return all(succeeded(smoke, name) for name in (
        "Require successful prerequisites", "Build Docker image", "Smoke Docker image",
    )) and not any(
        job["name"].startswith(("docker-prepare", "docker-push", "docker-manifest", "image-verify", "release"))
        and job["conclusion"] != "skipped" for job in jobs
    )


def main():
    require(len(sys.argv) == 1, "maintenance only accepts the policy checked in on master")
    verify_dispatch(os.environ)

    def git(*args):
        return subprocess.check_output(("git", *args), timeout=30)

    def api(path, *filters):
        args = tuple(item for f in filters for item in ("-f", f))
        return json.loads(subprocess.check_output(("gh", "api", "--method", "GET", path, *args), timeout=30))

    require(git("rev-parse", "HEAD").strip().decode() == os.environ["GITHUB_SHA"], "unexpected workflow checkout")
    origin = git("remote", "get-url", "origin").strip().decode()
    require(origin in (f"https://github.com/{REPO}", f"https://github.com/{REPO}.git"),
            "unexpected repository remote")
    prefix = f"repos/{REPO}"
    branch = api(f"{prefix}/branches/{quote(MAINTENANCE, safe='')}")
    require(branch["name"] == MAINTENANCE and branch["protected"] is True, "maintenance ref must be protected")
    require(branch["commit"]["sha"] == HEAD, "remote maintenance head changed")
    git("fetch", "--no-tags", "origin", f"refs/heads/{MAINTENANCE}")
    verify_source(git, HEAD, PARENT, TREE)
    dockerfile = git("show", f"{HEAD}:Dockerfile").splitlines()
    for key in ("BUN_VERSION", "BUN_DIGEST"):
        require(f"ARG {key}={os.environ[key]}".encode() in dockerfile,
                f"workflow {key} must match the reviewed maintenance source")
    runs = api(
        f"{prefix}/actions/workflows/main.yml/runs", f"branch={MAINTENANCE}",
        "event=workflow_dispatch", f"head_sha={HEAD}", "status=success", "per_page=10",
    )
    for run in runs["workflow_runs"]:
        require(isinstance(run["id"], int), "invalid workflow run ID")
        response = api(f"{prefix}/actions/runs/{run['id']}/jobs", "per_page=100")
        paths = response["jobs"]
        require(len(paths) == response["total_count"], "incomplete validation job results")
        if validated_run(run, paths):
            print(f"Exact unchanged full validation: {run['id']} for {HEAD}")
            with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf-8") as output:
                output.write(f"source={HEAD}\ngo_version={VERSION}\n")
            return
    raise ValueError("no successful full no-publish validation for the exact maintenance revision")


if __name__ == "__main__":
    try:
        main()
    except (ValueError, KeyError, OSError, subprocess.SubprocessError) as error:
        sys.exit(f"Maintenance image refused: {error}")
