"""Trusted GitHub control plane for the external triage workflow."""

import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import urllib.request

ROOT = Path(__file__).parent
TEMP = Path(os.environ.get("RUNNER_TEMP", "."))
STATE = TEMP / "triage-state.json"
RESULT = TEMP / "triage-result.json"
REPO = "nhost/nhost"
MODEL = "workers-ai/@cf/moonshotai/kimi-k2.7-code"
STAFF = {"admin", "maintain", "write"}
MARKER = re.compile(r"<!-- nhost-triage:v1 ([a-f0-9]{64}) ([a-z]+) -->$")
SENSITIVE = re.compile(
    r"(^|/)(auth|permissions?|security|billing|migrations?|vendor|node_modules|"
    r"\.[^/]+|[^/]*\.lock|[^/]*\.nix|package\.json|go\.(mod|sum)|Makefile)(/|$)", re.I
)


def output(name, value):
    with open(os.environ["GITHUB_OUTPUT"], "a") as out:
        print(f"{name}={value}", file=out)


def api(path, body=None, *, draft=False):
    cmd = ["gh", "api", f"repos/{REPO}/{path}"]
    env = os.environ.copy()
    if draft:
        env["GH_TOKEN"] = env["DRAFT_TOKEN"]
    if body is not None:
        cmd.extend(["--method", "POST", "--input", "-"])
    return json.loads(subprocess.check_output(
        cmd, input=json.dumps(body).encode() if body is not None else None, env=env
    ))


def write_access(user):
    return api(f"collaborators/{user}/permission")["permission"] in STAFF


def snapshot(number, event):
    issue = api(f"issues/{number}")
    author = issue["user"]
    labels = {item["name"].lower() for item in issue["labels"]}
    if (issue["state"] != "open" or issue["locked"] or "external" not in labels
            or author["type"] != "User" or issue["author_association"] in {"MEMBER", "OWNER"}
            or write_access(author["login"])):
        return None

    # Ignore edits to commands and commands from the reporter. Check the
    # original comment again at publication, including the live permission.
    trigger = event.get("comment")
    command = trigger["body"].strip() if trigger else ""
    if trigger and command in {"/nhost-start", "/nhost-triage"}:
        live = api(f"issues/comments/{int(trigger['id'])}")
        if (live["body"] != command or live["updated_at"] != trigger["updated_at"]
                or live["user"]["id"] != trigger["user"]["id"]
                or live["user"]["type"] != "User" or not write_access(live["user"]["login"])):
            return None

    comments = api(f"issues/{number}/comments?per_page=100")
    if len(comments) == 100:
        return None  # Do not decide on an incomplete discussion.
    prior = [match.groups() for c in comments
             if c["user"]["login"] == "github-actions[bot]"
             and (match := MARKER.search(c["body"]))]
    if trigger and command not in {"/nhost-start", "/nhost-triage"}:
        if (trigger["user"]["id"] != author["id"] or not prior
                or prior[-1][1] != "question" or len(prior) >= 3):
            return None

    data = {"number": number, "title": issue["title"], "body": issue["body"] or "",
            "replies": [c["body"] for c in comments if c["user"]["id"] == author["id"]][-5:],
            "kind": "pr" if "pull_request" in issue else "issue"}
    pr = api(f"pulls/{number}") if data["kind"] == "pr" else None
    if pr and (pr["base"]["ref"] != "main" or pr["state"] != "open"):
        return None
    base = pr["base"]["sha"] if pr else api("git/ref/heads/main")["object"]["sha"]
    head = pr["head"]["sha"] if pr else base
    if not all(re.fullmatch("[0-9a-f]{40}", sha) for sha in (head, base)):
        raise ValueError("Invalid Git revision")
    if pr:
        data["head"] = head
    digest = hashlib.sha256(json.dumps(data, sort_keys=True).encode()).hexdigest()
    approved = command == "/nhost-start"
    if approved and (not prior or prior[-1] != (digest, "staff")):
        return None
    if (prior and prior[-1][0] == digest and not approved
            and (command != "/nhost-triage" or prior[-1][1] == "staff")):
        return None
    return dict(data=data, base=base, head=head, digest=digest, approved=approved,
                private=bool(labels & {"security", "possible security concern"}))


def intake(event):
    number = os.environ["NUMBER"]
    if not re.fullmatch(r"[1-9][0-9]{0,9}", number):
        raise ValueError("Invalid issue number")
    state = snapshot(int(number), event)
    if not state:
        return
    data = state["data"]
    if state["private"]:
        state["route"] = "security"
    elif len(json.dumps(data)) > 24000:
        state["route"] = "hold"
    elif data["kind"] == "pr":
        files = api(f"pulls/{number}/files?per_page=100")
        if (not files or len(files) > 30 or any("patch" not in f for f in files)
                or sum(len(f["patch"]) for f in files) > 60000):
            state["route"] = "hold"
        else:
            data["files"] = [{"path": f["filename"], "patch": f["patch"]} for f in files]
            state["large"] = (len(files) > 8 or sum(f["changes"] for f in files) > 250
                              or any(SENSITIVE.search(f["filename"]) for f in files))
    else:
        if drafts(int(number)):
            return
    STATE.write_text(json.dumps(state))
    for key in ("base", "head"):
        output(key, state[key])
    output("ready", "true")


def gateway(payload):
    host = "https://gateway.ai.cloudflare.com/v1"
    url = f"{host}/{os.environ['CF_ACCOUNT']}/{os.environ['CF_GATEWAY']}/compat/chat/completions"
    headers = {"Content-Type": "application/json",
               "Authorization": "Bearer " + os.environ["CF_KEY"]}
    return urllib.request.urlopen(urllib.request.Request(
        url, data=json.dumps(dict(payload, model=MODEL)).encode(), headers=headers
    ), timeout=180)


def classify(state):
    if "route" not in state:
        instructions = (ROOT / "SKILL.md").read_text().split("---\n", 2)[2]
        request = {"messages": [{"role": "system", "content": instructions},
                                {"role": "user", "content": json.dumps(state["data"])}],
                   "max_tokens": 4096, "response_format": {"type": "json_object"}}
        with gateway(request) as response:
            result = json.loads(json.load(response)["choices"][0]["message"]["content"])
        route, message = result["route"], result["message"]
        if route not in {"small", "question", "hold", "staff", "security"}:
            raise ValueError("Unknown triage result")
        if not isinstance(message, str) or not 1 <= len(message.strip()) <= 500:
            raise ValueError("Invalid triage message")
        if route == "small" and state.get("large"):
            route = "staff"
        state.update(route=route, message=message)
    STATE.write_text(json.dumps(state))
    if state["route"] == "small" or (state["route"] == "staff" and state["approved"]):
        output("work", "true")


def drafts(number):
    return api(f"pulls?state=all&head=nhost:nhost-triage/issue-{number}")


def git(*args, data=None, env=None):
    return subprocess.check_output(["git", *args], input=data, env=env).decode().strip()


def check_patch(patch, approved):
    # Work against the trusted index. No agent worktree, Git config, commit
    # metadata or remote is reused by this publisher.
    if not patch or len(patch) > 160000:
        raise ValueError("Missing or oversized patch")
    git("apply", "--cached", "--whitespace=error", "-", data=patch.encode())
    git("diff", "--cached", "--check")
    stats = git("diff", "--cached", "--no-renames", "--numstat").splitlines()
    limits = (30, 1500) if approved else (8, 250)
    if not 1 <= len(stats) <= limits[0]:
        raise ValueError("File count outside the approved scope")
    total = 0
    for line in stats:
        added, removed, path = line.split("\t")
        total += int(added) + int(removed)
        if (not re.fullmatch(r"(?:services|cli|internal|dashboard|docs|landing|examples|"
                            r"packages|templates|tools)/[a-zA-Z0-9_/.\-]+\.(?:go|ts|tsx|js|jsx|md|mdx|css|astro)", path)
                or SENSITIVE.search(path) or not git("ls-files", "-s", "--", path).startswith("100644 ")):
            raise ValueError("File outside the draft allowlist")
    if total > limits[1]:
        raise ValueError("Patch outside the approved scope")
    return len(stats)


def draft(state, patch):
    number = state["data"]["number"]
    branch = f"nhost-triage/issue-{number}"
    if drafts(number) or git("rev-parse", "HEAD") != state["base"]:
        raise ValueError("Existing PR or stale main")
    count = check_patch(patch, state["approved"])
    subject = re.sub(r"[^\w .,()-]", "", state["data"]["title"]).strip()[:72]
    title = f"fix({component()}): {subject or 'address reported issue'} (#{number})"
    env = dict(os.environ, GH_TOKEN=os.environ["DRAFT_TOKEN"])
    for kind in ("AUTHOR", "COMMITTER"):
        env[f"GIT_{kind}_NAME"] = "nhost-helper-bot[bot]"
        env[f"GIT_{kind}_EMAIL"] = "nhost-helper-bot[bot]@users.noreply.github.com"
    commit = git("commit-tree", git("write-tree"), "-p", state["base"], "-m", title, env=env)
    # An empty expected value creates a branch only if it does not exist.
    git("-c", "credential.helper=!gh auth git-credential", "push",
        f"--force-with-lease=refs/heads/{branch}:", "origin",
        f"{commit}:refs/heads/{branch}", env=env)
    pr = api("pulls", {"base": "main", "head": branch, "title": title, "draft": True,
                        "body": f"Proposed automated fix for #{number} across {count} file(s).\n\n"
                                + quote(state["message"]) + "\n\n"
                                f"Review commit `{commit}` before applying `safe_to_test`. "
                                "Full CI requires approval on each new commit."}, draft=True)
    return f"Opened draft #{pr['number']} for maintainer review."


def component():
    path = git("diff", "--cached", "--name-only").splitlines()[0]
    scope = re.sub("^(services|packages)/", "", path).split("/")[0]
    return {"internal": "internal/lib", "tools": "ci"}.get(scope, scope)


def quote(value):
    # Keep model text inert, including mentions, images, HTML and commands.
    return "\n".join("    " + line.replace("@", "＠").replace("`", "'")
                     for line in value[:4000].splitlines() if line.strip())


def publish(state, event):
    number = state["data"]["number"]
    current = snapshot(number, event)
    if not current or any(current[k] != state[k] for k in ("digest", "head", "base", "approved", "private")):
        print("Skipping stale or superseded triage.")
        return
    route = state.get("route", "hold")
    reply = quote(state.get("message", ""))
    if route == "security":
        reply = "Please use [private vulnerability reporting](https://github.com/nhost/nhost/security/advisories/new). Do not post secrets here."
    elif route == "staff" and not state["approved"]:
        reply += "\n\nThis needs an Nhost decision. A maintainer can confirm this scope with `/nhost-start`."
    elif route == "hold":
        reply += "\n\nLeaving this for a maintainer to assess."
    elif route != "question":
        route = "manual"
        reply = "I couldn't complete this safely. A maintainer can inspect the run and retry with `/nhost-triage`."
        if RESULT.exists():
            result = json.loads(RESULT.read_text())
            if state["data"]["kind"] == "pr":
                route = "review"
                reply = f"Nhost Code review for `{state['head']}`\n\n" + quote(result["review"])
            elif os.environ.get("DRAFT_TOKEN"):
                try:
                    reply = draft(state, result["patch"])
                    route = "draft"
                except ValueError:
                    reply = "This fix needs manual review before publication."
    marker = f"<!-- nhost-triage:v1 {state['digest']} {route} -->"
    api(f"issues/{number}/comments", {"body": f"**Nhost triage**\n\n{reply}\n\n{marker}"})


if __name__ == "__main__":
    operation = sys.argv[1]
    if operation == "classify":
        classify(json.loads(STATE.read_text()))
    else:
        event = json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_text())
        if operation == "intake":
            intake(event)
        elif operation == "publish":
            publish(json.loads(STATE.read_text()), event)
