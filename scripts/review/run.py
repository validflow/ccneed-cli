#!/usr/bin/env python3
"""Minimal, whiteboard-isolated CX Review runner for CCNeed CLI.

1. Reads a pre-fetched unified diff (``--diff-file`` or ``gh pr diff``) or
   falls back to local ``git diff``, with noise filtering and size budgets so
   CI never needs a full ``fetch-depth: 0`` clone.
2. Runs Codex CLI in a clean temporary ``HOME`` + ``CODEX_HOME`` (``auth.json``
   only, mode ``0600``), stripped of all GitHub/infra tokens, using
   ``--ephemeral --ignore-user-config --ignore-rules --sandbox read-only`` with
   guaranteed cleanup in ``finally``.
3. Upserts a single sticky PR comment in-place via ``PATCH`` (zero comment
   spam) and skips docs-only PRs cleanly.
"""

from __future__ import annotations

import argparse
import fnmatch
import json
import os
import re
import shutil
import signal
import subprocess
import tempfile
import time
from collections.abc import Mapping, Sequence
from pathlib import Path

DEFAULT_MODEL = "gpt-6.1-terra"
MAX_DIFF_CHARS = 120_000
MAX_FILE_DIFF_CHARS = 25_000
FAST_LINE_LIMIT = 500
COMMENT_MARKER_PREFIX = "<!-- cx-review-state:v1 "
COMMENT_MARKER_RE = re.compile(r"<!--\s*cx-review-state:v1\s+(\{.*?\})\s*-->")
SUMMARY_COUNT_RE = re.compile(
    r"\|\s*(Critical|Important|Minor)\s*\|\s*(\d+)\s*\|", re.IGNORECASE
)
DIFF_HEADER_RE = re.compile(
    r'^diff --git (?:"?a/(?P<a>.+?)"?) (?:"?b/(?P<b>.+?)"?)$'
)

NOISE_PATTERNS: tuple[str, ...] = (
    "go.sum",
    "**/go.sum",
    "package-lock.json",
    "**/package-lock.json",
    "pnpm-lock.yaml",
    "**/pnpm-lock.yaml",
    "yarn.lock",
    "**/yarn.lock",
    "**/*.snap",
    "**/__snapshots__/**",
    "**/*.generated.*",
    "**/dist/**",
    "**/*.min.js",
    "**/*.min.css",
    "**/*.map",
    "**/*.png",
    "**/*.jpg",
    "**/*.jpeg",
    "**/*.gif",
    "**/*.webp",
    "**/*.ico",
    "**/*.svg",
    "**/*.pdf",
    "**/*.mp4",
    "**/*.mp3",
    "**/*.woff",
    "**/*.woff2",
    "**/*.ttf",
    "**/*.otf",
    "**/*.eot",
)
HIGH_RISK_PATTERNS: tuple[str, ...] = (
    ".github/workflows/**",
    "scripts/review/**",
    "scripts/release/**",
    "scripts/npm/**",
    "internal/auth/**",
    "internal/credential/**",
    "internal/api/**",
    "internal/localfile/**",
    "hooks/**",
    "plugins/**",
    "**/*auth*",
    "**/*security*",
    "**/*permission*",
    "**/*token*",
)

ALLOWED_AUTH_ENV = frozenset(
    {"CODEX_ACCESS_TOKEN", "OPENAI_API_KEY", "OPENAI_BASE_URL"}
)
STRIPPED_EXACT = frozenset(
    {
        "CODEX_AUTH_JSON",
        "GH_TOKEN",
        "GITHUB_TOKEN",
        "GH_PAT",
        "GITHUB_PAT",
        "NPM_TOKEN",
        "NODE_AUTH_TOKEN",
    }
)
STRIPPED_PREFIXES = (
    "GH_",
    "GITHUB_",
    "AWS_",
    "ALIYUN_",
    "MULTICA_",
    "SUPABASE_",
    "NACOS_",
    "WEBHOOK_",
)
STRIPPED_SUBSTRINGS = (
    "_TOKEN",
    "_SECRET",
    "_PASSWORD",
    "_PRIVATE_KEY",
    "_API_KEY",
    "_WEBHOOK",
)


def _matches_any(path: str, patterns: Sequence[str]) -> bool:
    norm = path.strip()
    while norm.startswith("./"):
        norm = norm[2:]
    return any(
        fnmatch.fnmatch(norm, pat)
        or (pat.startswith("**/") and fnmatch.fnmatch(norm, pat[3:]))
        for pat in patterns
    )


def is_docs_only(paths: Sequence[str]) -> bool:
    """Return True when all changed files are pure docs or root markdown files."""
    if not paths:
        return False
    for path in paths:
        norm = path.lstrip("./")
        if norm.startswith("skills/"):
            return False
        if not (
            (norm.startswith("docs/") and norm.endswith(".md"))
            or norm
            in {
                "README.md",
                "README.zh.md",
                "CONTRIBUTING.md",
                "SECURITY.md",
                "CLAUDE.md",
                "AGENTS.md",
                ".github/REVIEW.md",
                ".editorconfig",
                ".gitignore",
                "LICENSE",
            }
        ):
            return False
    return True


def select_reasoning_effort(
    changed_files: Sequence[str], changed_lines: int
) -> str:
    """Route large or high-risk changes to ``high`` effort, else ``medium``."""
    if changed_lines > FAST_LINE_LIMIT:
        return "high"
    if any(_matches_any(p, HIGH_RISK_PATTERNS) for p in changed_files):
        return "high"
    return "medium"


def _extract_diff_path(header_line: str) -> str:
    match = DIFF_HEADER_RE.match(header_line.strip())
    if not match:
        return ""
    b_path = match.group("b").strip('"')
    a_path = match.group("a").strip('"')
    if b_path and b_path != "/dev/null":
        return b_path
    return a_path


def parse_unified_diff(
    raw_diff: str,
) -> tuple[list[str], list[str], int, str]:
    """Filter and budget a unified git diff string.

    Returns:
        Tuple ``(reviewable_files, skipped_files, changed_lines, diff_text)``.
    """
    sections: list[tuple[str, str]] = []
    cur_path = ""
    cur_lines: list[str] = []

    for line in raw_diff.splitlines(keepends=True):
        if line.startswith("diff --git "):
            if cur_path:
                sections.append((cur_path, "".join(cur_lines)))
            cur_path = _extract_diff_path(line)
            cur_lines = [line]
        elif cur_path:
            cur_lines.append(line)
    if cur_path:
        sections.append((cur_path, "".join(cur_lines)))

    reviewable: list[str] = []
    skipped: list[str] = []
    changed_lines = 0
    chunks: list[str] = []
    total_chars = 0
    truncated_files: list[str] = []

    for path, body in sections:
        if _matches_any(path, NOISE_PATTERNS):
            skipped.append(path)
            continue
        reviewable.append(path)
        for line in body.splitlines():
            if (line.startswith("+") and not line.startswith("+++ ")) or (
                line.startswith("-") and not line.startswith("--- ")
            ):
                changed_lines += 1
        file_diff = body
        if len(file_diff) > MAX_FILE_DIFF_CHARS:
            file_diff = (
                file_diff[:MAX_FILE_DIFF_CHARS]
                + f"\n... [truncated; inspect `{path}` in repo] ...\n"
            )
            truncated_files.append(path)
        if total_chars + len(file_diff) > MAX_DIFF_CHARS:
            truncated_files.append(path)
            continue
        chunks.append(file_diff)
        total_chars += len(file_diff)

    if truncated_files:
        chunks.append(
            "\n# Omitted/truncated files due to diff budget "
            "(read directly from repo as needed):\n"
            + "\n".join(f"- {p}" for p in dict.fromkeys(truncated_files))
        )
    return reviewable, skipped, changed_lines, "\n".join(chunks)


def _run_git(args: Sequence[str], cwd: Path) -> str:
    res = subprocess.run(
        ["git", *args],
        cwd=cwd,
        capture_output=True,
        text=True,
        check=True,
    )
    return res.stdout


def collect_git_diff(
    workdir: Path, base_ref: str, head_ref: str = "HEAD"
) -> tuple[list[str], list[str], int, str]:
    """Collect and filter a local git diff against ``base_ref``."""
    base = base_ref
    for candidate in (f"origin/{base_ref}", base_ref):
        probe = subprocess.run(
            ["git", "rev-parse", "--verify", "--quiet", candidate],
            cwd=workdir,
            capture_output=True,
        )
        if probe.returncode == 0:
            base = candidate
            break
    mb = _run_git(["merge-base", base, head_ref], workdir).strip()
    raw_diff = _run_git(["diff", "--unified=3", f"{mb}..{head_ref}"], workdir)
    return parse_unified_diff(raw_diff)


def fetch_pr_diff(repo: str, pr_number: int) -> str:
    """Fetch unified PR diff directly from GitHub without git history."""
    return subprocess.check_output(
        ["gh", "pr", "diff", str(pr_number), "--repo", repo],
        text=True,
    )


def build_isolated_env(
    source_env: Mapping[str, str], *, isolated_root: Path
) -> dict[str, str]:
    """Create clean HOME + CODEX_HOME (auth.json only) and strip secrets."""
    iso_home = isolated_root / "home"
    iso_codex = isolated_root / "codex_home"
    iso_tmp = isolated_root / "tmp"
    for directory in (iso_home, iso_codex, iso_tmp):
        directory.mkdir(parents=True, exist_ok=True)

    auth_json = source_env.get("CODEX_AUTH_JSON", "").strip()
    has_env_auth = bool(
        source_env.get("CODEX_ACCESS_TOKEN")
        or source_env.get("OPENAI_API_KEY")
    )
    if auth_json:
        dst_auth = iso_codex / "auth.json"
        dst_auth.write_text(auth_json, encoding="utf-8")
        os.chmod(dst_auth, 0o600)
    elif not has_env_auth:
        src_codex = Path(
            source_env.get("CODEX_HOME")
            or (Path(source_env.get("HOME", str(Path.home()))) / ".codex")
        )
        auth_file = src_codex / "auth.json"
        if auth_file.is_file():
            dst_auth = iso_codex / "auth.json"
            shutil.copy2(auth_file, dst_auth)
            os.chmod(dst_auth, 0o600)

    clean: dict[str, str] = {}
    for key, value in source_env.items():
        upper = key.upper()
        if upper in ALLOWED_AUTH_ENV:
            clean[key] = value
        elif (
            upper in STRIPPED_EXACT
            or any(upper.startswith(p) for p in STRIPPED_PREFIXES)
            or any(s in upper for s in STRIPPED_SUBSTRINGS)
        ):
            continue
        elif upper in {
            "HOME",
            "CODEX_HOME",
            "TMPDIR",
            "XDG_CONFIG_HOME",
            "XDG_DATA_HOME",
            "XDG_CACHE_HOME",
        }:
            continue
        else:
            clean[key] = value

    extra_bins = "/opt/homebrew/bin:/usr/local/bin"
    clean["PATH"] = (
        f"{extra_bins}:{clean['PATH']}" if clean.get("PATH") else extra_bins
    )
    clean["HOME"] = str(iso_home)
    clean["CODEX_HOME"] = str(iso_codex)
    clean["TMPDIR"] = str(iso_tmp)
    clean["XDG_CONFIG_HOME"] = str(iso_home / ".config")
    clean["XDG_DATA_HOME"] = str(iso_home / ".local" / "share")
    clean["XDG_CACHE_HOME"] = str(iso_home / ".cache")
    clean["CI"] = "true"
    return clean


def build_codex_cmd(
    *, out_path: Path, effort: str, model: str, workdir: Path
) -> list[str]:
    """Build hardened ``codex exec`` command (never passes ``--trust``)."""
    cmd = [
        "codex",
        "exec",
        "--ephemeral",
        "--ignore-user-config",
        "--ignore-rules",
        "--sandbox",
        "read-only",
        "--color",
        "never",
        "--effort",
        effort,
    ]
    cleaned_model = model.strip()
    if cleaned_model:
        cmd.extend(["-m", cleaned_model])
    cmd.extend(["-C", str(workdir), "-o", str(out_path)])
    return cmd


def _kill_pg(proc: subprocess.Popen[str]) -> None:
    for sig in (signal.SIGTERM, signal.SIGKILL):
        try:
            os.killpg(proc.pid, sig)
        except ProcessLookupError:
            return
        try:
            proc.wait(timeout=5)
            return
        except subprocess.TimeoutExpired:
            continue


def run_codex_isolated(
    *,
    prompt: str,
    workdir: Path,
    effort: str,
    model: str,
    timeout_s: int,
    source_env: Mapping[str, str] | None = None,
) -> tuple[str, float]:
    """Execute Codex CLI inside an ephemeral isolated directory."""
    base_tmp = os.environ.get("RUNNER_TEMP") or None
    isolated_root = Path(tempfile.mkdtemp(prefix="cx-review-", dir=base_tmp))
    t0 = time.monotonic()
    try:
        env = build_isolated_env(
            source_env if source_env is not None else os.environ,
            isolated_root=isolated_root,
        )
        out_path = isolated_root / "report.md"
        cmd = build_codex_cmd(
            out_path=out_path, effort=effort, model=model, workdir=workdir
        )
        proc = subprocess.Popen(
            cmd,
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
            env=env,
            start_new_session=True,
        )
        try:
            _stdout, stderr = proc.communicate(input=prompt, timeout=timeout_s)
        except subprocess.TimeoutExpired as exc:
            _kill_pg(proc)
            raise RuntimeError(
                f"codex exec timed out after {timeout_s}s"
            ) from exc
        if proc.returncode != 0:
            raise RuntimeError(
                f"codex exec failed (rc={proc.returncode}): {stderr[-1000:]}"
            )
        text = (
            out_path.read_text(encoding="utf-8").strip()
            if out_path.is_file()
            else ""
        )
        if not text:
            raise RuntimeError("codex exec produced empty report")
        return text, round(time.monotonic() - t0, 1)
    finally:
        shutil.rmtree(isolated_root, ignore_errors=True)


def format_final_comment(
    raw_report: str,
    *,
    pr_number: int,
    pr_title: str,
    head_sha: str,
    effort: str,
    duration_s: float,
) -> str:
    """Normalize Markdown report with PR metadata, summary table, and marker."""
    body = raw_report.strip()
    if body.startswith("```"):
        body = re.sub(r"^```[a-zA-Z]*\n|\n```$", "", body).strip()
    if "## Code Review Report" not in body:
        body = f"## Code Review Report\n\n{body}"
    meta_line = (
        f"**PR**: #{pr_number} — {pr_title}\n"
        f"**Commit**: `{head_sha[:10]}` · **Effort**: `{effort}` · "
        f"**Duration**: `{duration_s}s`"
    )
    if not re.search(rf"^\*\*PR\*\*:\s*#{pr_number}\b", body, flags=re.M):
        body = body.replace(
            "## Code Review Report",
            f"## Code Review Report\n\n{meta_line}",
            1,
        )
    found_rows = {m.group(1).lower() for m in SUMMARY_COUNT_RE.finditer(body)}
    if found_rows != {"critical", "important", "minor"}:
        body += (
            "\n\n### Summary\n\n"
            "| Severity | Count |\n"
            "| --- | --- |\n"
            "| Critical | 0 |\n"
            "| Important | 0 |\n"
            "| Minor | 0 |"
        )
    state = json.dumps({"head_sha": head_sha}, separators=(",", ":"))
    footer = (
        "\n\n---\n"
        "Review by CX Review (Codex CLI) · Comment `/cx-review` to re-run\n"
        f"{COMMENT_MARKER_PREFIX}{state} -->"
    )
    return COMMENT_MARKER_RE.sub("", body).rstrip() + footer


def upsert_sticky_comment(repo: str, pr_number: int, body: str) -> str:
    """Create or PATCH the single bot sticky review comment on the PR."""
    raw = subprocess.check_output(
        [
            "gh",
            "api",
            "--paginate",
            "--slurp",
            f"repos/{repo}/issues/{pr_number}/comments",
        ],
        text=True,
    )
    pages = json.loads(raw)
    comments = [
        item
        for page in pages
        for item in (page if isinstance(page, list) else [page])
    ]
    existing_id: int | None = None
    for comment in comments:
        author = str((comment.get("user") or {}).get("login") or "")
        cbody = str(comment.get("body") or "")
        if author == "github-actions[bot]" and (
            COMMENT_MARKER_PREFIX in cbody or "## Code Review Report" in cbody
        ):
            existing_id = int(comment["id"])
    payload = json.dumps({"body": body})
    if existing_id is not None:
        subprocess.run(
            [
                "gh",
                "api",
                "--method",
                "PATCH",
                f"repos/{repo}/issues/comments/{existing_id}",
                "--input",
                "-",
            ],
            input=payload,
            text=True,
            check=True,
            stdout=subprocess.DEVNULL,
        )
        return f"updated:{existing_id}"
    subprocess.run(
        [
            "gh",
            "api",
            "--method",
            "POST",
            f"repos/{repo}/issues/{pr_number}/comments",
            "--input",
            "-",
        ],
        input=payload,
        text=True,
        check=True,
        stdout=subprocess.DEVNULL,
    )
    return "created"


def build_prompt(
    *,
    review_md: str,
    pr_number: int,
    pr_title: str,
    pr_body: str,
    base_ref: str,
    head_sha: str,
    reviewable: Sequence[str],
    skipped: Sequence[str],
    diff_text: str,
) -> str:
    """Assemble final prompt combining contract, PR metadata, and diff."""
    skipped_block = (
        "\n".join(f"- {p}" for p in skipped[:40]) if skipped else "(none)"
    )
    files_block = "\n".join(f"- {p}" for p in reviewable[:120])
    return (
        f"{review_md.strip()}\n\n"
        f"---\n\n"
        f"## Pull Request Context\n"
        f"- **PR**: #{pr_number} — {pr_title}\n"
        f"- **Base**: `{base_ref}` · **Head SHA**: `{head_sha}`\n"
        f"- **Reviewable files ({len(reviewable)})**:\n{files_block}\n"
        f"- **Skipped noise files ({len(skipped)})**:\n{skipped_block}\n\n"
        f"### PR Description\n{(pr_body or '(empty)')[:4000]}\n\n"
        f"### Filtered Diff\n```diff\n{diff_text}\n```\n"
    )


def fetch_pr_meta(repo: str, pr_number: int) -> dict[str, str]:
    """Fetch PR metadata via ``gh pr view``."""
    raw = subprocess.check_output(
        [
            "gh",
            "pr",
            "view",
            str(pr_number),
            "--repo",
            repo,
            "--json",
            "title,body,baseRefName,headRefOid",
        ],
        text=True,
    )
    return _normalize_pr_meta(json.loads(raw), pr_number=pr_number)


def _normalize_pr_meta(
    data: Mapping[str, object], *, pr_number: int
) -> dict[str, str]:
    return {
        "title": str(data.get("title") or f"PR #{pr_number}"),
        "body": str(data.get("body") or ""),
        "base_ref": str(
            data.get("base_ref") or data.get("baseRefName") or "main"
        ),
        "head_sha": str(data.get("head_sha") or data.get("headRefOid") or ""),
    }


def parse_args(argv: Sequence[str] | None = None) -> argparse.Namespace:
    """Parse CLI arguments."""
    parser = argparse.ArgumentParser(description="Run isolated CX Review.")
    parser.add_argument("--repo", default="")
    parser.add_argument("--pr", type=int, default=0)
    parser.add_argument("--base-ref", default="")
    parser.add_argument("--head-ref", default="HEAD")
    parser.add_argument(
        "--diff-file",
        default="",
        help="Optional pre-fetched unified diff file (avoids full git clone).",
    )
    parser.add_argument(
        "--pr-meta-file",
        default="",
        help="Optional pre-fetched PR metadata JSON file.",
    )
    parser.add_argument(
        "--publish-file",
        default="",
        help="Publish an existing markdown report via sticky PR comment.",
    )
    parser.add_argument("--review-md", default=".github/REVIEW.md")
    parser.add_argument("--workdir", default=".")
    parser.add_argument(
        "--model", default=os.environ.get("CODEX_REVIEW_MODEL", DEFAULT_MODEL)
    )
    parser.add_argument("--effort", choices=["", "medium", "high"], default="")
    parser.add_argument(
        "--dry-run",
        action="store_true",
        help="Print report instead of posting to GitHub.",
    )
    parser.add_argument(
        "--out-file",
        default="",
        help="Optional path to write final markdown report.",
    )
    return parser.parse_args(argv)


def main(argv: Sequence[str] | None = None) -> int:
    """CLI entrypoint."""
    args = parse_args(argv)

    if args.publish_file:
        if not (args.repo and args.pr):
            raise SystemExit("--publish-file requires --repo and --pr")
        body = Path(args.publish_file).read_text(encoding="utf-8")
        action = upsert_sticky_comment(args.repo, args.pr, body)
        print(f"CX Review published ({action})")
        return 0

    workdir = Path(args.workdir).resolve()
    review_md_path = Path(args.review_md)
    if not review_md_path.is_absolute() and not review_md_path.exists():
        review_md_path = workdir / review_md_path
    review_md = review_md_path.read_text(encoding="utf-8")

    if args.pr_meta_file:
        raw_meta = json.loads(
            Path(args.pr_meta_file).read_text(encoding="utf-8")
        )
        meta = _normalize_pr_meta(raw_meta, pr_number=args.pr)
        if args.base_ref:
            meta["base_ref"] = args.base_ref
    elif args.repo and args.pr:
        meta = fetch_pr_meta(args.repo, args.pr)
        if args.base_ref:
            meta["base_ref"] = args.base_ref
    else:
        head_sha = _run_git(["rev-parse", args.head_ref], workdir).strip()
        meta = {
            "title": f"Local review ({args.head_ref})",
            "body": "",
            "base_ref": args.base_ref or "main",
            "head_sha": head_sha,
        }

    if not meta["head_sha"]:
        meta["head_sha"] = _run_git(
            ["rev-parse", args.head_ref], workdir
        ).strip()

    if args.diff_file:
        raw_diff = Path(args.diff_file).read_text(encoding="utf-8")
        reviewable, skipped, changed_lines, diff_text = parse_unified_diff(
            raw_diff
        )
    elif args.repo and args.pr:
        raw_diff = fetch_pr_diff(args.repo, args.pr)
        reviewable, skipped, changed_lines, diff_text = parse_unified_diff(
            raw_diff
        )
    else:
        reviewable, skipped, changed_lines, diff_text = collect_git_diff(
            workdir, meta["base_ref"], args.head_ref
        )

    if not reviewable or is_docs_only(reviewable):
        effort = "skip"
        duration_s = 0.0
        raw_report = (
            "## Code Review Report\n\n"
            "> ✅ **Approved** — Documentation-only change; "
            "skipped deep AI review.\n\n"
            "### Summary\n\n"
            "| Severity | Count |\n"
            "| --- | --- |\n"
            "| Critical | 0 |\n"
            "| Important | 0 |\n"
            "| Minor | 0 |\n\n"
            "### Findings\n\nNo blocking issues found."
        )
    else:
        effort = args.effort or select_reasoning_effort(
            reviewable, changed_lines
        )
        timeout_s = 480 if effort == "high" else 360
        prompt = build_prompt(
            review_md=review_md,
            pr_number=args.pr,
            pr_title=meta["title"],
            pr_body=meta["body"],
            base_ref=meta["base_ref"],
            head_sha=meta["head_sha"],
            reviewable=reviewable,
            skipped=skipped,
            diff_text=diff_text,
        )
        raw_report, duration_s = run_codex_isolated(
            prompt=prompt,
            workdir=workdir,
            effort=effort,
            model=args.model,
            timeout_s=timeout_s,
        )

    final_md = format_final_comment(
        raw_report,
        pr_number=args.pr,
        pr_title=meta["title"],
        head_sha=meta["head_sha"],
        effort=effort,
        duration_s=duration_s,
    )
    if args.out_file:
        Path(args.out_file).write_text(final_md, encoding="utf-8")
    if args.dry_run or not (args.repo and args.pr):
        print(final_md)
    else:
        action = upsert_sticky_comment(args.repo, args.pr, final_md)
        print(
            f"CX Review published ({action}, effort={effort}, "
            f"duration={duration_s}s)"
        )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
