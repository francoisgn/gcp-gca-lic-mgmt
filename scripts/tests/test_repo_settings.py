"""Tests of scripts/repo-settings.py: computing the changes (pure) and applying them (simulated HTTP, no network).

Run: python3 -m unittest discover -s scripts/tests -v
"""
import importlib.util
import json
import pathlib
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("repo_settings", ROOT / "scripts" / "repo-settings.py")
rs = importlib.util.module_from_spec(spec)
spec.loader.exec_module(rs)

SHIPPED = ROOT / ".github" / "repo-settings.json"
RULESET = {"name": "protected default branch", "target": "branch", "enforcement": "active",
           "conditions": {"ref_name": {"include": ["~DEFAULT_BRANCH"], "exclude": []}},
           "rules": [{"type": "deletion"}, {"type": "non_fast_forward"}]}
EMPTY = {"repository": {}, "topics": [], "rulesets": []}
ALL_ON = {"dependabot_alerts": True, "dependabot_security_updates": True, "secret_scanning": True,
          "secret_scanning_push_protection": True, "private_vulnerability_reporting": True,
          "default_workflow_permissions": "read", "can_approve_pull_request_reviews": False,
          "code_scanning_default_setup": "configured"}
ALL_OFF = {"dependabot_alerts": False, "dependabot_security_updates": False, "secret_scanning": False,
           "secret_scanning_push_protection": False, "private_vulnerability_reporting": False,
           "default_workflow_permissions": "write", "can_approve_pull_request_reviews": True,
           "code_scanning_default_setup": "not-configured"}


class FakeGitHub:
    """In-memory repository answering the endpoints the script calls; records every request.

    `deny`: {(method, path): status} → that call raises ApiError (a token without the permission, a feature that
    is not available).
    """

    def __init__(self, security=None, repository=None, topics=(), rulesets=(), deny=None):
        self.security = dict(ALL_OFF if security is None else security)
        self.repository = dict(repository or {})
        self.topics = list(topics)
        self.rulesets = [dict(r) for r in rulesets]
        self.deny = dict(deny or {})
        self.sent = []

    def writes(self):
        return [(m, p, b) for m, p, b in self.sent if m != "GET"]

    def __call__(self, method, path, body=None):
        self.sent.append((method, path, body))
        base = "/repos/o/r"
        if (method, path) in self.deny:
            raise rs.ApiError(method, path, self.deny[(method, path)], "denied")
        s = self.security
        toggles = {f"{base}/vulnerability-alerts": "dependabot_alerts",
                   f"{base}/automated-security-fixes": "dependabot_security_updates",
                   f"{base}/private-vulnerability-reporting": "private_vulnerability_reporting"}
        if method == "GET":
            if path == base:
                status = {k: {"status": "enabled" if s[k] else "disabled"}
                          for k in ("secret_scanning", "secret_scanning_push_protection")}
                return dict(self.repository, security_and_analysis=status)
            if path == f"{base}/topics":
                return {"names": list(self.topics)}
            if path == f"{base}/rulesets?includes_parents=false":
                return [{"id": r["id"], "name": r["name"]} for r in self.rulesets]
            if path.startswith(f"{base}/rulesets/"):
                return next(r for r in self.rulesets if str(r["id"]) == path.rsplit("/", 1)[1])
            if path == f"{base}/vulnerability-alerts":
                if not s["dependabot_alerts"]:
                    raise rs.ApiError(method, path, 404, "Not Found")
                return {}  # 204
            if path == f"{base}/automated-security-fixes":
                if not s["dependabot_security_updates"]:
                    raise rs.ApiError(method, path, 404, "Not Found")
                return {"enabled": True, "paused": False}
            if path == f"{base}/private-vulnerability-reporting":
                return {"enabled": s["private_vulnerability_reporting"]}
            if path == f"{base}/actions/permissions/workflow":
                return {k: s[k] for k in ("default_workflow_permissions", "can_approve_pull_request_reviews")}
            if path == f"{base}/code-scanning/default-setup":
                return {"state": s["code_scanning_default_setup"], "languages": ["go"], "query_suite": "default"}
        elif path in toggles and method in ("PUT", "DELETE"):
            s[toggles[path]] = method == "PUT"
            return {}
        elif (method, path) == ("PATCH", base):
            for k, v in body.pop("security_and_analysis", {}).items():
                s[k] = v["status"] == "enabled"
            self.repository.update(body)
            return {}
        elif (method, path) == ("PUT", f"{base}/topics"):
            self.topics = body["names"]
            return {}
        elif (method, path) == ("POST", f"{base}/rulesets"):
            self.rulesets.append(dict(body, id=100 + len(self.rulesets)))
            return {}
        elif method == "PUT" and path.startswith(f"{base}/rulesets/"):
            ruleset_id = int(path.rsplit("/", 1)[1])
            self.rulesets = [dict(body, id=ruleset_id) if r["id"] == ruleset_id else r for r in self.rulesets]
            return {}
        elif (method, path) == ("PUT", f"{base}/actions/permissions/workflow"):
            s.update(body)
            return {}
        elif (method, path) == ("PATCH", f"{base}/code-scanning/default-setup"):
            s["code_scanning_default_setup"] = body["state"]
            return {"run_id": 1}
        raise AssertionError(f"unexpected request: {method} {path}")


class PlanTests(unittest.TestCase):
    def test_nothing_to_do_when_aligned(self):
        desired = {"repository": {"description": "x", "has_wiki": False}, "topics": ["b", "a"], "rulesets": []}
        current = {"repository": {"description": "x", "has_wiki": False, "name": "r"}, "topics": ["a", "b"], "rulesets": []}
        self.assertEqual(rs.plan(desired, current), [])

    def test_repository_fields_only_changed_ones(self):
        actions = rs.plan({"repository": {"description": "new", "has_wiki": False}},
                          {"repository": {"description": "old", "has_wiki": False}, "topics": [], "rulesets": []})
        self.assertEqual(actions, [{"op": "patch-repo", "fields": {"description": "new"}}])

    def test_topics_replaced_as_a_set(self):
        actions = rs.plan({"topics": ["cloud-run", "golang"]}, {"repository": {}, "topics": ["old"], "rulesets": []})
        self.assertEqual(actions, [{"op": "put-topics", "names": ["cloud-run", "golang"]}])

    def test_placeholder_description_is_never_sent(self):
        desired = {"repository": {"description": "<one sentence: what the project does, for whom>", "has_wiki": False}}
        actions = rs.plan(desired, {"repository": {"description": "", "has_wiki": True}, "topics": [], "rulesets": []})
        self.assertEqual(actions, [{"op": "patch-repo", "fields": {"has_wiki": False}}])

    def test_identity_complete(self):
        self.assertEqual(rs.identity_gaps({"repository": {"description": "A portal."}, "topics": ["golang", "gcp"]}), [])

    def test_identity_gaps_on_missing_or_placeholder_description(self):
        for repo in ({}, {"description": ""}, {"description": "<one sentence>"}):
            gaps = rs.identity_gaps({"repository": repo, "topics": ["golang"]})
            self.assertEqual(len(gaps), 1, repo)
            self.assertIn("description", gaps[0])

    def test_identity_gaps_on_empty_or_invalid_topics(self):
        ok = {"description": "A portal."}
        self.assertIn("topics", rs.identity_gaps({"repository": ok, "topics": []})[0])
        self.assertIn("topics", rs.identity_gaps({"repository": ok})[0])
        for bad in ("Cloud Run", "CI", "-go", "x" * 51):
            self.assertIn(bad, rs.identity_gaps({"repository": ok, "topics": ["golang", bad]})[0])
        self.assertIn("20", rs.identity_gaps({"repository": ok, "topics": [f"t{i}" for i in range(21)]})[0])

    def test_ruleset_created_then_updated_by_name(self):
        created = rs.plan({"rulesets": [RULESET]}, EMPTY)
        self.assertEqual([a["op"] for a in created], ["create-ruleset"])
        current = dict(RULESET, id=42, rules=[{"type": "deletion"}])
        updated = rs.plan({"rulesets": [RULESET]}, dict(EMPTY, rulesets=[current]))
        self.assertEqual([(a["op"], a.get("id")) for a in updated], [("update-ruleset", 42)])
        same = rs.plan({"rulesets": [RULESET]}, dict(EMPTY, rulesets=[dict(RULESET, id=42, source="o/r", node_id="n")]))
        self.assertEqual(same, [])

    def test_api_defaults_absent_from_file_do_not_cause_updates(self):
        desired = {"rulesets": [{"name": "p", "target": "branch", "enforcement": "active",
                                 "rules": [{"type": "pull_request", "parameters": {"required_approving_review_count": 0}},
                                           {"type": "required_status_checks", "parameters": {
                                               "required_status_checks": [{"context": "CI OK"}]}}]}]}
        api = {"id": 9, "name": "p", "target": "branch", "enforcement": "active", "source_type": "Repository",
               "rules": [{"type": "required_status_checks", "parameters": {
                             "do_not_enforce_on_create": False,
                             "required_status_checks": [{"context": "CI OK", "integration_id": 1}]}},
                         {"type": "pull_request", "parameters": {"required_approving_review_count": 0,
                                                                 "allowed_merge_methods": ["merge", "squash"]}}]}
        self.assertEqual(rs.plan(desired, dict(EMPTY, rulesets=[api])), [])

    def test_extra_rule_in_github_or_changed_value_triggers_update(self):
        desired = {"rulesets": [{"name": "p", "rules": [{"type": "deletion"}]}]}
        extra = {"id": 9, "name": "p", "rules": [{"type": "deletion"}, {"type": "non_fast_forward"}]}
        changed = {"id": 9, "name": "p", "rules": [{"type": "creation"}]}
        for cur in (extra, changed):
            self.assertEqual([a["op"] for a in rs.plan(desired, dict(EMPTY, rulesets=[cur]))], ["update-ruleset"])

    def test_bypass_added_by_hand_is_a_drift_when_file_declares_none(self):
        desired = {"rulesets": [{"name": "p", "bypass_actors": [], "rules": [{"type": "deletion"}]}]}
        hand = {"id": 9, "name": "p", "rules": [{"type": "deletion"}],
                "bypass_actors": [{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always"}]}
        self.assertEqual([a["op"] for a in rs.plan(desired, dict(EMPTY, rulesets=[hand]))], ["update-ruleset"])

    def test_duplicate_ruleset_names_are_rejected(self):
        with self.assertRaises(ValueError):
            rs.plan({"rulesets": [{"name": "p"}, {"name": "p"}]}, EMPTY)

    def test_current_without_repository_key(self):
        self.assertEqual(rs.plan({"repository": {"description": "d"}}, {})[0]["op"], "patch-repo")

    def test_unmanaged_rulesets_are_never_deleted(self):
        current = dict(EMPTY, rulesets=[dict(RULESET, id=7, name="by hand")])
        self.assertEqual(rs.plan({"rulesets": []}, current), [])

    def test_absent_sections_are_left_alone(self):
        current = {"repository": {"description": "x"}, "topics": ["a"], "rulesets": [], "security": dict(ALL_OFF)}
        self.assertEqual(rs.plan({}, current), [])

    def test_unknown_section_is_rejected_but_comments_allowed(self):
        with self.assertRaises(ValueError):
            rs.plan({"ruleset": []}, EMPTY)  # typo: otherwise silently ignored
        self.assertEqual(rs.plan({"$comment": "doc"}, EMPTY), [])

    def test_unknown_repository_field_is_rejected(self):
        with self.assertRaises(ValueError):
            rs.plan({"repository": {"visibility": "public"}}, EMPTY)


class SecurityPlanTests(unittest.TestCase):
    def test_nothing_to_do_when_aligned(self):
        self.assertEqual(rs.plan({"security": ALL_ON}, dict(EMPTY, security=dict(ALL_ON))), [])

    def test_one_action_per_differing_setting_in_order_of_application(self):
        actions = rs.plan({"security": dict(reversed(list(ALL_ON.items())))}, dict(EMPTY, security=dict(ALL_OFF)))
        self.assertEqual([a["op"] for a in actions], ["security"] * len(ALL_ON))
        self.assertEqual([a["setting"] for a in actions], list(rs.SECURITY_FIELDS))  # alerts before updates...
        self.assertEqual({a["setting"]: a["value"] for a in actions}, ALL_ON)

    def test_only_changed_settings(self):
        current = dict(ALL_ON, secret_scanning_push_protection=False, default_workflow_permissions="write")
        actions = rs.plan({"security": ALL_ON}, dict(EMPTY, security=current))
        self.assertEqual(actions, [{"op": "security", "setting": "secret_scanning_push_protection", "value": True},
                                   {"op": "security", "setting": "default_workflow_permissions", "value": "read"}])

    def test_settings_absent_from_the_file_are_left_alone(self):
        actions = rs.plan({"security": {"dependabot_alerts": True}}, dict(EMPTY, security=dict(ALL_OFF)))
        self.assertEqual(actions, [{"op": "security", "setting": "dependabot_alerts", "value": True}])

    def test_turning_a_setting_off_is_planned_too(self):
        actions = rs.plan({"security": {"can_approve_pull_request_reviews": False,
                                        "code_scanning_default_setup": "not-configured"}},
                          dict(EMPTY, security=dict(ALL_ON, can_approve_pull_request_reviews=True)))
        self.assertEqual([(a["setting"], a["value"]) for a in actions],
                         [("can_approve_pull_request_reviews", False), ("code_scanning_default_setup", "not-configured")])

    def test_unreadable_setting_gives_no_action(self):
        current = dict(EMPTY, security={"dependabot_alerts": True}, security_errors={"secret_scanning": "read: 403"})
        self.assertEqual(rs.plan({"security": {"dependabot_alerts": True, "secret_scanning": True}}, current), [])

    def test_unknown_setting_or_value_is_rejected(self):
        for security in ({"codeql": True}, {"dependabot_alerts": "enabled"}, {"dependabot_alerts": 1},
                         {"default_workflow_permissions": "admin"}, {"code_scanning_default_setup": True},
                         {"can_approve_pull_request_reviews": None}):
            with self.assertRaises(ValueError, msg=security):
                rs.plan({"security": security}, EMPTY)

    def test_comment_allowed_in_the_section(self):
        self.assertEqual(rs.plan({"security": {"$comment": "doc"}}, EMPTY), [])

    def test_describe(self):
        self.assertEqual(rs.describe({"op": "security", "setting": "secret_scanning", "value": True}),
                         "security: secret_scanning → true")


class SecurityReadTests(unittest.TestCase):
    def test_reads_every_setting_with_get_only(self):
        for state in (ALL_ON, ALL_OFF):
            gh = FakeGitHub(security=state)
            cur = rs.read_current("o/r", gh, ALL_ON)
            self.assertEqual((cur["security"], cur["security_errors"]), (state, {}))
            self.assertEqual({m for m, _, _ in gh.sent}, {"GET"})

    def test_only_the_settings_of_the_file_are_read(self):
        gh = FakeGitHub()
        cur = rs.read_current("o/r", gh, {"private_vulnerability_reporting": True})
        self.assertEqual(cur["security"], {"private_vulnerability_reporting": False})
        self.assertNotIn("/repos/o/r/code-scanning/default-setup", [p for _, p, _ in gh.sent])
        self.assertEqual(rs.read_current("o/r", FakeGitHub())["security"], {})

    def test_paused_or_disabled_security_updates_read_as_off(self):
        def http(method, path, body=None):
            return {"enabled": False, "paused": False}
        values, errors = rs.read_security("o/r", http, {"dependabot_security_updates": True}, {})
        self.assertEqual((values, errors), ({"dependabot_security_updates": False}, {}))

    def test_refused_read_is_reported_for_its_setting_only(self):
        gh = FakeGitHub(security=ALL_ON, deny={("GET", "/repos/o/r/code-scanning/default-setup"): 403,
                                               ("GET", "/repos/o/r/vulnerability-alerts"): 403,
                                               ("GET", "/repos/o/r/private-vulnerability-reporting"): 404})
        cur = rs.read_current("o/r", gh, ALL_ON)
        self.assertEqual(sorted(cur["security_errors"]),
                         ["code_scanning_default_setup", "dependabot_alerts", "private_vulnerability_reporting"])
        self.assertIn("403", cur["security_errors"]["code_scanning_default_setup"])
        self.assertEqual(sorted(cur["security"]), sorted(set(ALL_ON) - set(cur["security_errors"])))

    def test_missing_security_and_analysis_block_is_an_error_not_off(self):
        def http(method, path, body=None):
            raise AssertionError("no request expected")
        for repository in ({}, {"security_and_analysis": None}, {"security_and_analysis": {"secret_scanning": {}}}):
            values, errors = rs.read_security("o/r", http, {"secret_scanning": True}, repository)
            self.assertEqual((values, list(errors)), ({}, ["secret_scanning"]), repository)

    def test_unexpected_response_is_an_error(self):
        def http(method, path, body=None):
            return []
        values, errors = rs.read_security("o/r", http, {"default_workflow_permissions": "read"}, {})
        self.assertEqual((values, errors), ({}, {"default_workflow_permissions": "read: unexpected response"}))


class ApplyTests(unittest.TestCase):
    def test_apply_sends_expected_requests(self):
        gh = FakeGitHub(rulesets=[dict(RULESET, id=42)])
        actions = [{"op": "patch-repo", "fields": {"description": "d"}},
                   {"op": "put-topics", "names": ["a"]},
                   {"op": "create-ruleset", "ruleset": dict(RULESET, name="new")},
                   {"op": "update-ruleset", "id": 42, "ruleset": RULESET}]
        self.assertEqual(rs.apply("o/r", actions, gh), {})
        self.assertEqual([(m, p) for m, p, _ in gh.sent], [("PATCH", "/repos/o/r"), ("PUT", "/repos/o/r/topics"),
                                                           ("POST", "/repos/o/r/rulesets"), ("PUT", "/repos/o/r/rulesets/42")])
        self.assertEqual(gh.sent[1][2], {"names": ["a"]})

    def test_read_current_fetches_full_rulesets(self):
        gh = FakeGitHub(repository={"description": "d"}, topics=["a"], rulesets=[dict(RULESET, id=1)])
        cur = rs.read_current("o/r", gh)
        self.assertEqual((cur["topics"], cur["rulesets"][0]["rules"]), (["a"], RULESET["rules"]))
        self.assertEqual(cur["repository"]["description"], "d")

    def test_security_requests(self):
        base = "/repos/o/r"
        expected = {
            ("dependabot_alerts", True): ("PUT", f"{base}/vulnerability-alerts", None),
            ("dependabot_alerts", False): ("DELETE", f"{base}/vulnerability-alerts", None),
            ("dependabot_security_updates", True): ("PUT", f"{base}/automated-security-fixes", None),
            ("dependabot_security_updates", False): ("DELETE", f"{base}/automated-security-fixes", None),
            ("secret_scanning", True): ("PATCH", base, {"security_and_analysis": {"secret_scanning": {"status": "enabled"}}}),
            ("secret_scanning_push_protection", False): (
                "PATCH", base, {"security_and_analysis": {"secret_scanning_push_protection": {"status": "disabled"}}}),
            ("private_vulnerability_reporting", True): ("PUT", f"{base}/private-vulnerability-reporting", None),
            ("private_vulnerability_reporting", False): ("DELETE", f"{base}/private-vulnerability-reporting", None),
            ("default_workflow_permissions", "read"): (
                "PUT", f"{base}/actions/permissions/workflow", {"default_workflow_permissions": "read"}),
            ("can_approve_pull_request_reviews", False): (
                "PUT", f"{base}/actions/permissions/workflow", {"can_approve_pull_request_reviews": False}),
            ("code_scanning_default_setup", "configured"): (
                "PATCH", f"{base}/code-scanning/default-setup", {"state": "configured"}),
        }
        self.assertEqual({setting for setting, _ in expected}, set(rs.SECURITY_FIELDS))
        for (setting, value), request in expected.items():
            sent = []
            rs.apply_security("o/r", setting, value, lambda m, p, b=None: sent.append((m, p, b)) or {})
            self.assertEqual(sent, [request], setting)

    def test_refused_security_write_does_not_stop_the_others(self):
        gh = FakeGitHub(deny={("PATCH", "/repos/o/r/code-scanning/default-setup"): 403,
                              ("PUT", "/repos/o/r/vulnerability-alerts"): 404})
        actions = rs.plan({"security": ALL_ON}, rs.read_current("o/r", gh, ALL_ON))
        errors = rs.apply("o/r", actions, gh)
        self.assertEqual(sorted(errors), ["code_scanning_default_setup", "dependabot_alerts"])
        self.assertIn("403", errors["code_scanning_default_setup"])
        self.assertEqual(gh.security, dict(ALL_ON, dependabot_alerts=False, code_scanning_default_setup="not-configured"))

    def test_refused_write_outside_security_raises(self):
        gh = FakeGitHub(deny={("PUT", "/repos/o/r/topics"): 403})
        with self.assertRaises(rs.ApiError):
            rs.apply("o/r", [{"op": "put-topics", "names": ["a"]}], gh)


class RunTests(unittest.TestCase):
    """End to end on the fake repository: the exit codes the workflow relies on."""

    def run_(self, desired, gh, do_apply):
        lines = []
        return rs.run(desired, "o/r", gh, do_apply, out=lines.append), "\n".join(lines)

    def test_plan_exits_2_on_gaps_and_writes_nothing(self):
        gh = FakeGitHub()
        code, text = self.run_({"security": ALL_ON, "topics": ["golang"]}, gh, False)
        self.assertEqual((code, gh.writes()), (2, []))
        self.assertIn("security: dependabot_alerts → true", text)
        self.assertIn("topics → golang", text)

    def test_apply_then_plan_is_aligned(self):
        gh = FakeGitHub()
        desired = {"repository": {"delete_branch_on_merge": True}, "topics": ["golang"], "rulesets": [RULESET],
                   "security": ALL_ON}
        self.assertEqual(self.run_(desired, gh, True)[0], 0)
        self.assertEqual(gh.security, ALL_ON)
        before = len(gh.writes())
        self.assertEqual(self.run_(desired, gh, False)[0], 0)
        self.assertEqual(self.run_(desired, gh, True)[0], 0)
        self.assertEqual(len(gh.writes()), before)  # idempotent: nothing is sent again

    def test_apply_exits_1_when_a_security_write_is_refused(self):
        gh = FakeGitHub(deny={("PUT", "/repos/o/r/private-vulnerability-reporting"): 403})
        code, text = self.run_({"security": ALL_ON}, gh, True)
        self.assertEqual(code, 1)
        self.assertIn("::error::security.private_vulnerability_reporting not applied", text)
        self.assertEqual(gh.security, dict(ALL_ON, private_vulnerability_reporting=False))  # the others went on

    def test_apply_exits_1_when_a_security_read_is_refused_even_if_aligned(self):
        gh = FakeGitHub(security=ALL_ON, deny={("GET", "/repos/o/r/actions/permissions/workflow"): 403})
        code, text = self.run_({"security": ALL_ON}, gh, True)
        self.assertEqual((code, gh.writes()), (1, []))
        self.assertIn("::error::security.default_workflow_permissions not read", text)
        self.assertIn("::error::security.can_approve_pull_request_reviews not read", text)

    def test_plan_exits_1_when_a_security_read_is_refused(self):
        gh = FakeGitHub(deny={("GET", "/repos/o/r/code-scanning/default-setup"): 404})
        self.assertEqual(self.run_({"security": ALL_ON}, gh, False)[0], 1)

    def test_failure_outside_security_exits_1(self):
        gh = FakeGitHub(deny={("GET", "/repos/o/r/topics"): 403})
        code, text = self.run_({"topics": ["golang"]}, gh, False)
        self.assertEqual(code, 1)
        self.assertIn("HTTP 403", text)


class ShippedSettingsTests(unittest.TestCase):
    def setUp(self):
        self.shipped = json.loads(SHIPPED.read_text(encoding="utf-8"))

    def test_valid_and_complete(self):
        actions = rs.plan(self.shipped, dict(EMPTY, security=dict(ALL_OFF)))  # raises if a field is unknown
        self.assertEqual(rs.identity_gaps(self.shipped), [])
        self.assertEqual({a["setting"]: a["value"] for a in actions if a["op"] == "security"}, ALL_ON)

    def test_description_fits_github(self):
        self.assertLessEqual(len(self.shipped["repository"]["description"]), 350)

    def test_wiki_is_not_turned_off(self):
        self.assertIsNot(self.shipped["repository"].get("has_wiki"), False)  # published by wiki.yml

    def test_no_bypass_and_default_branch_only(self):
        for ruleset in self.shipped["rulesets"]:
            self.assertEqual(ruleset.get("bypass_actors"), [])
            self.assertEqual(ruleset["conditions"]["ref_name"]["include"], ["~DEFAULT_BRANCH"])

    def test_required_checks_are_jobs_of_the_pull_request_workflow(self):
        """A required check that no job reports would block every pull request."""
        ci = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        self.assertRegex(ci, r"(?m)^  pull_request:")
        for ruleset in self.shipped["rulesets"]:
            for rule in ruleset["rules"]:
                if rule["type"] == "required_status_checks":
                    for check in rule["parameters"]["required_status_checks"]:
                        self.assertRegex(ci, rf"(?m)^    name: {check['context']}$")

    def test_aligned_after_apply_on_a_fresh_repository(self):
        gh = FakeGitHub()
        self.assertEqual(rs.run(self.shipped, "o/r", gh, True, out=lambda _: None), 0)
        self.assertEqual(rs.run(self.shipped, "o/r", gh, False, out=lambda _: None), 0)


if __name__ == "__main__":
    unittest.main()
