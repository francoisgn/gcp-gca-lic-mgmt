#!/usr/bin/env python3
"""GitHub repository settings described in a versioned file (.github/repo-settings.json), applied by CI.

Origin: ported from scripts/repo-settings.py of belayline-agentic-harness (MIT, see THIRD_PARTY_NOTICES.md); the
"security" section was added here.

The settings of the repository are changed through a pull request on this file, never by hand: on merge, the
settings.yml workflow runs this script with an administration token (secret REPO_ADMIN_TOKEN).

Sections (all optional; a missing section is left untouched):
  "repository": fields of PATCH /repos/{owner}/{repo} listed in REPO_FIELDS; a description still a placeholder
                (`<...>`) is not sent;
  "topics":     full list of topics (replaces the existing one);
  Description or topics missing or invalid: warning, without blocking.
  "rulesets":   managed rulesets, identified by their `name` (created or updated; a ruleset missing from the file is
                never deleted: remove it by hand, on purpose);
  "security":   settings listed in SECURITY_FIELDS (Dependabot, secret scanning, private vulnerability reporting,
                default permissions of the workflow token, code scanning default setup). Each one is read and
                written on its own: a refused call is reported for that setting, the others go on, and the run
                exits 1.
Usage: repo-settings.py --repo owner/name [--file .github/repo-settings.json] [--apply]
Without --apply: prints the plan and exits 2 if there are gaps (drift check), 0 otherwise. Exit 1: a call failed.
Token: GH_TOKEN variable (fine-grained, limited to the repository, "Administration: read and write"; "Metadata:
read" comes with it). Standard library only.
"""
import argparse
import json
import os
import re
import sys
import urllib.error
import urllib.request

REPO_FIELDS = {"description", "homepage", "has_issues", "has_projects", "has_wiki", "has_discussions",
               "allow_squash_merge", "allow_merge_commit", "allow_rebase_merge", "allow_auto_merge",
               "delete_branch_on_merge", "allow_update_branch", "web_commit_signoff_required",
               "squash_merge_commit_title", "squash_merge_commit_message"}
RULESET_KEYS = ("name", "target", "enforcement", "conditions", "rules", "bypass_actors")
ON_OFF = (True, False)
# Managed security settings → allowed values. The order is the order of application: Dependabot security updates
# need the alerts, push protection needs secret scanning.
SECURITY_FIELDS = {
    "dependabot_alerts": ON_OFF,
    "dependabot_security_updates": ON_OFF,
    "secret_scanning": ON_OFF,
    "secret_scanning_push_protection": ON_OFF,
    "private_vulnerability_reporting": ON_OFF,
    "default_workflow_permissions": ("read", "write"),
    "can_approve_pull_request_reviews": ON_OFF,
    "code_scanning_default_setup": ("configured", "not-configured"),
}
SECTIONS = ("repository", "topics", "rulesets", "security")
API = "https://api.github.com"
# GitHub rules for a topic: lowercase letters, digits, hyphens, 50 characters at most, 20 topics at most per repository
# (https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/customizing-your-repository/classifying-your-repository-with-topics)
TOPIC = re.compile(r"^[a-z0-9][a-z0-9-]{0,49}$")
MAX_TOPICS = 20


class ApiError(Exception):
    """A refused or failed API call; `status` is the HTTP status code."""

    def __init__(self, method, path, status, detail=""):
        super().__init__(f"{method} {path}: HTTP {status} {detail}".strip())
        self.status = status


def _placeholder(text):
    """True for a description that is empty or still a placeholder (`<one sentence: ...>`)."""
    text = (text or "").strip()
    return not text or (text.startswith("<") and text.endswith(">"))


def identity_gaps(desired):
    """What is missing for the repository to say what it is; pure function."""
    gaps = []
    if _placeholder((desired.get("repository") or {}).get("description")):
        gaps.append("description missing or still a placeholder: one sentence, what the project does and for whom")
    topics = desired.get("topics") or []
    bad = [t for t in topics if not isinstance(t, str) or not TOPIC.match(t)]
    if not topics:
        gaps.append("topics missing: 5 to 15 keywords (domain, technology, use)")
    elif bad:
        gaps.append(f"invalid topics {bad}: lowercase letters, digits and hyphens, 50 characters at most")
    elif len(set(topics)) > MAX_TOPICS:
        gaps.append(f"too many topics ({len(set(topics))}): {MAX_TOPICS} at most")
    return gaps


def _covers(actual, wanted):
    """`actual` (API response) contains `wanted` (file): keys of the file ⊆ response, recursively.

    The API returns default values the file does not state (`allowed_merge_methods`, `integration_id`...): they are
    not drift. Lists are compared without order, item by item, at equal length (one more rule on the GitHub side IS
    drift).
    """
    if isinstance(wanted, dict):
        return isinstance(actual, dict) and all(k in actual and _covers(actual[k], v) for k, v in wanted.items())
    if isinstance(wanted, list):
        if not isinstance(actual, list) or len(actual) != len(wanted):
            return False
        remaining = list(actual)
        for w in wanted:
            match = next((i for i, a in enumerate(remaining) if _covers(a, w)), None)
            if match is None:
                return False
            remaining.pop(match)
        return True
    return actual == wanted


def _sections(desired):
    """The file without its "$comment" keys; raises on an unknown section (a typo would be silently ignored)."""
    desired = {k: v for k, v in desired.items() if not k.startswith("$")}  # "$comment": documentation of the file
    unknown = sorted(set(desired) - set(SECTIONS))
    if unknown:
        raise ValueError(f"unknown sections: {unknown} (allowed: {', '.join(SECTIONS)})")
    return desired


def _security(desired):
    """The "security" section, validated: managed settings and allowed values only."""
    security = {k: v for k, v in (desired.get("security") or {}).items() if not k.startswith("$")}
    unknown = sorted(set(security) - set(SECURITY_FIELDS))
    if unknown:
        raise ValueError(f"unmanaged security settings: {unknown} (allowed: {list(SECURITY_FIELDS)})")
    for key, value in security.items():
        # `is`, not `==`: 1 and 0 are not accepted for true and false.
        if not any(value is allowed or (isinstance(value, str) and value == allowed)
                   for allowed in SECURITY_FIELDS[key]):
            raise ValueError(f"security.{key}: {value!r} (allowed: {list(SECURITY_FIELDS[key])})")
    return security


def plan(desired, current):
    """Actions to take so that `current` looks like `desired` (pure function).

    A security setting that could not be read (absent from `current["security"]`) gives no action: its read error
    is reported apart (`current["security_errors"]`).
    """
    actions = []
    desired = _sections(desired)
    repo = desired.get("repository")
    if repo is not None:
        unknown = sorted(set(repo) - REPO_FIELDS)
        if unknown:
            raise ValueError(f"unmanaged repository fields: {unknown} (allowed: {sorted(REPO_FIELDS)})")
        fields = {k: v for k, v in repo.items() if current.get("repository", {}).get(k) != v
                  and not (k == "description" and _placeholder(v))}  # a placeholder never goes to GitHub
        if fields:
            actions.append({"op": "patch-repo", "fields": fields})
    if desired.get("topics") is not None:
        names = sorted(set(desired["topics"]))
        if names != sorted(current.get("topics", [])):
            actions.append({"op": "put-topics", "names": names})
    names = [r.get("name") for r in desired.get("rulesets") or []]
    duplicates = sorted({n for n in names if names.count(n) > 1})
    if duplicates:
        raise ValueError(f"rulesets declared twice: {duplicates} (the name identifies a ruleset)")
    by_name = {r["name"]: r for r in current.get("rulesets", [])}
    for ruleset in desired.get("rulesets") or []:
        wanted = {k: ruleset[k] for k in RULESET_KEYS if k in ruleset}
        existing = by_name.get(ruleset["name"])
        if existing is None:
            actions.append({"op": "create-ruleset", "ruleset": wanted})
        elif not _covers(existing, wanted):
            actions.append({"op": "update-ruleset", "id": existing["id"], "ruleset": wanted})
    security = _security(desired)
    known = current.get("security", {})
    for key in SECURITY_FIELDS:  # order of application
        if key in security and key in known and known[key] != security[key]:
            actions.append({"op": "security", "setting": key, "value": security[key]})
    return actions


def _analysis(repository, feature):
    """Status of a `security_and_analysis` feature in the response of GET /repos/{owner}/{repo}.

    The block is only returned to a caller with admin permission on the repository.
    https://docs.github.com/en/rest/repos/repos#get-a-repository
    """
    block = (repository.get("security_and_analysis") or {}).get(feature)
    if not isinstance(block, dict) or block.get("status") not in ("enabled", "disabled"):
        raise ApiError("GET", "/repos/{owner}/{repo}", 403,
                       f"security_and_analysis.{feature} is not in the response (admin permission needed)")
    return block["status"] == "enabled"


def _enabled(http, path):
    """For the endpoints documented as "404 when not enabled": False on a 404, else `enabled` of the response
    (True for an empty one, 204)."""
    try:
        return http("GET", path).get("enabled", True) is True
    except ApiError as e:
        if e.status == 404:
            return False
        raise


def read_security(repo, http, wanted, repository):
    """Current value of each setting of `wanted`, with GET calls only: (values, errors by setting).

    Only the settings present in the file are read. A failed read is recorded for its setting and the others go on.
    """
    readers = {
        # 204 = enabled, 404 = not enabled ("Administration: read").
        # https://docs.github.com/en/rest/repos/repos#check-if-vulnerability-alerts-are-enabled-for-a-repository
        "dependabot_alerts": lambda: _enabled(http, f"/repos/{repo}/vulnerability-alerts"),
        # 200 {"enabled": bool, "paused": bool}, 404 = not enabled ("Administration: read").
        # https://docs.github.com/en/rest/repos/repos#check-if-dependabot-security-updates-are-enabled-for-a-repository
        "dependabot_security_updates": lambda: _enabled(http, f"/repos/{repo}/automated-security-fixes"),
        "secret_scanning": lambda: _analysis(repository, "secret_scanning"),
        "secret_scanning_push_protection": lambda: _analysis(repository, "secret_scanning_push_protection"),
        # 200 {"enabled": bool} ("Metadata: read").
        # https://docs.github.com/en/rest/repos/repos#check-if-private-vulnerability-reporting-is-enabled-for-a-repository
        "private_vulnerability_reporting": lambda: http(
            "GET", f"/repos/{repo}/private-vulnerability-reporting")["enabled"],
        # 200 {"default_workflow_permissions": "read"|"write", "can_approve_pull_request_reviews": bool}
        # ("Administration: read").
        # https://docs.github.com/en/rest/actions/permissions#get-default-workflow-permissions-for-a-repository
        "default_workflow_permissions": lambda: http(
            "GET", f"/repos/{repo}/actions/permissions/workflow")["default_workflow_permissions"],
        "can_approve_pull_request_reviews": lambda: http(
            "GET", f"/repos/{repo}/actions/permissions/workflow")["can_approve_pull_request_reviews"],
        # 200 {"state": "configured"|"not-configured", ...} ("Administration: read").
        # https://docs.github.com/en/rest/code-scanning/code-scanning#get-a-code-scanning-default-setup-configuration
        "code_scanning_default_setup": lambda: http("GET", f"/repos/{repo}/code-scanning/default-setup")["state"],
    }
    values, errors = {}, {}
    for key in SECURITY_FIELDS:
        if key not in wanted:
            continue
        try:
            values[key] = readers[key]()
        except ApiError as e:
            errors[key] = f"read: {e}"
        except (KeyError, TypeError, AttributeError):
            errors[key] = "read: unexpected response"
    return values, errors


def read_current(repo, http, security=()):
    """Current state. `security`: the settings of the "security" section to read (none by default)."""
    rulesets = [http("GET", f"/repos/{repo}/rulesets/{r['id']}")
                for r in http("GET", f"/repos/{repo}/rulesets?includes_parents=false")]
    repository = http("GET", f"/repos/{repo}")
    values, errors = read_security(repo, http, security, repository)
    return {"repository": repository,
            "topics": http("GET", f"/repos/{repo}/topics").get("names", []),
            "rulesets": rulesets,
            "security": values,
            "security_errors": errors}


def apply_security(repo, setting, value, http):
    """One write for one security setting; every endpoint needs "Administration: write" on the repository."""
    if setting == "dependabot_alerts":
        # PUT enables (also the dependency graph), DELETE disables; 204.
        # https://docs.github.com/en/rest/repos/repos#enable-vulnerability-alerts
        # https://docs.github.com/en/rest/repos/repos#disable-vulnerability-alerts
        http("PUT" if value else "DELETE", f"/repos/{repo}/vulnerability-alerts")
    elif setting == "dependabot_security_updates":
        # https://docs.github.com/en/rest/repos/repos#enable-dependabot-security-updates
        # https://docs.github.com/en/rest/repos/repos#disable-dependabot-security-updates
        http("PUT" if value else "DELETE", f"/repos/{repo}/automated-security-fixes")
    elif setting in ("secret_scanning", "secret_scanning_push_protection"):
        # `security_and_analysis` of "Update a repository".
        # https://docs.github.com/en/rest/repos/repos#update-a-repository
        http("PATCH", f"/repos/{repo}",
             {"security_and_analysis": {setting: {"status": "enabled" if value else "disabled"}}})
    elif setting == "private_vulnerability_reporting":
        # https://docs.github.com/en/rest/repos/repos#enable-private-vulnerability-reporting-for-a-repository
        # https://docs.github.com/en/rest/repos/repos#disable-private-vulnerability-reporting-for-a-repository
        http("PUT" if value else "DELETE", f"/repos/{repo}/private-vulnerability-reporting")
    elif setting in ("default_workflow_permissions", "can_approve_pull_request_reviews"):
        # Both body parameters are optional: only the changed one is sent; 204.
        # https://docs.github.com/en/rest/actions/permissions#set-default-workflow-permissions-for-a-repository
        http("PUT", f"/repos/{repo}/actions/permissions/workflow", {setting: value})
    elif setting == "code_scanning_default_setup":
        # 200, or 202 with the run that configures CodeQL (languages, query suite: GitHub's defaults).
        # https://docs.github.com/en/rest/code-scanning/code-scanning#update-a-code-scanning-default-setup-configuration
        http("PATCH", f"/repos/{repo}/code-scanning/default-setup", {"state": value})
    else:
        raise ValueError(f"unmanaged security setting: {setting}")


def apply(repo, actions, http):
    """Applies the actions. Returns the errors of the security settings, by setting; another failure raises."""
    errors = {}
    for a in actions:
        if a["op"] == "patch-repo":
            http("PATCH", f"/repos/{repo}", a["fields"])
        elif a["op"] == "put-topics":
            http("PUT", f"/repos/{repo}/topics", {"names": a["names"]})
        elif a["op"] == "create-ruleset":
            http("POST", f"/repos/{repo}/rulesets", a["ruleset"])
        elif a["op"] == "update-ruleset":
            http("PUT", f"/repos/{repo}/rulesets/{a['id']}", a["ruleset"])
        elif a["op"] == "security":
            try:
                apply_security(repo, a["setting"], a["value"], http)
            except ApiError as e:
                errors[a["setting"]] = f"write: {e}"
    return errors


def github(token):
    def http(method, path, body=None):
        req = urllib.request.Request(API + path, method=method,
                                     data=None if body is None else json.dumps(body).encode(),
                                     headers={"Authorization": f"Bearer {token}",
                                              "Accept": "application/vnd.github+json",
                                              "X-GitHub-Api-Version": "2022-11-28",
                                              "User-Agent": "repo-settings"})
        try:
            with urllib.request.urlopen(req, timeout=30) as resp:
                raw = resp.read()
        except urllib.error.HTTPError as e:
            raise ApiError(method, path, e.code, e.read().decode(errors="replace")[:500]) from None
        return json.loads(raw) if raw else {}
    return http


def describe(a):
    if a["op"] == "patch-repo":
        return "repository: " + ", ".join(f"{k} → {json.dumps(v, ensure_ascii=False)}" for k, v in a["fields"].items())
    if a["op"] == "put-topics":
        return "topics → " + ", ".join(a["names"])
    if a["op"] == "security":
        return f"security: {a['setting']} → {json.dumps(a['value'])}"
    return f"ruleset \"{a['ruleset']['name']}\": {'create' if a['op'] == 'create-ruleset' else 'update'}"


def run(desired, repo, http, do_apply, out=print):
    """Plan, then apply if asked. Exit code: 0 aligned or applied, 2 gaps without --apply, 1 a call failed."""
    try:
        current = read_current(repo, http, _security(_sections(desired)))
        actions = plan(desired, current)
    except ApiError as e:
        out(f"✘ {e}")
        return 1
    errors = dict(current["security_errors"])
    for act in actions:
        out(f"- {describe(act)}")
    if actions and do_apply:
        try:
            errors.update(apply(repo, actions, http))
        except ApiError as e:
            out(f"✘ {e}")
            return 1
    for setting, message in errors.items():
        out(f"::error::security.{setting} not {'applied' if message.startswith('write') else 'read'}: {message}")
    if errors:
        out(f"✘ {len(errors)} security setting(s) in error: check the permissions of the token "
            "(\"Administration: read and write\") and that the feature is available for this repository.")
        return 1
    if not actions:
        out("🟢 Settings match the file.")
        return 0
    if not do_apply:
        out(f"🟠 {len(actions)} gap(s); --apply to apply.")
        return 2
    out(f"🟢 {len(actions)} change(s) applied.")
    return 0


def main():
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--repo", required=True, help="owner/name")
    ap.add_argument("--file", default=".github/repo-settings.json")
    ap.add_argument("--apply", action="store_true", help="apply the plan (default: print it, exit 2 on gaps)")
    a = ap.parse_args()
    token = os.environ.get("GH_TOKEN")
    if not token:
        raise SystemExit("✘ GH_TOKEN missing (secret REPO_ADMIN_TOKEN: token with \"Administration: read and write\" on the repository)")
    with open(a.file, encoding="utf-8") as f:
        desired = json.load(f)
    for gap in identity_gaps(desired):
        print(f"::warning file={a.file}::{gap}")
    return run(desired, a.repo, github(token), a.apply)


if __name__ == "__main__":
    sys.exit(main())
