import { describe, expect, setSystemTime, test } from "bun:test";
import type { BbPluginApi, ExperimentalPluginRpcHandlersWithContext } from "@get-bb/plugin-sdk";
import { experimental_sanitizeInheritedChildProcessEnv as sanitize } from "@get-bb/plugin-sdk/host";
import plugin from "../server";
import { allowed } from "../src/args";
import { candidates, cleanEnv, standardDirs } from "../src/env";
import { left, limitingWindows } from "../src/format";
import { inviteMessage } from "../src/invite";
import { BusyError, Jobs } from "../src/jobs";
import { errorMessage, redact } from "../src/message";
import { autoInstallable, installRefusal, phaseOf, type HostFacts } from "../src/phase";
import { NoTeamError, teamSource, type SourceMachine } from "../src/team-source";
import type { Probe, RunInput } from "../src/contract";
import { readReport } from "../src/report";
import type { rpcContract } from "../src/rpc";
import { atLeast, SCHEMA_VERSION } from "../src/version";

describe("cleanEnv", () => {
  const env = {
    PATH: "/Applications/bb.app/Contents/Resources/app.asar.unpacked/node_modules/bb-app/host-daemon/dist:/home/user/.bb/bin:/home/user/.local/bin:/usr/bin:/usr/bin::/opt/homebrew/bin",
    BB_CLI: "/home/user/.bb/bin/bb",
    BB_SERVER_URL: "http://127.0.0.1:1",
    NODE_ENV: "production",
    HOME: "/home/user",
    ANTHROPIC_BASE_URL: "http://127.0.0.1:1/api/v1/plugins/account-pool/claude",
    CODEX_POOL_AUTH_TOKEN: "made-up",
  };
  const out = cleanEnv(env, sanitize);

  test("drops BB's variables and its folders from PATH", () => {
    expect(out.BB_CLI).toBeUndefined();
    expect(out.BB_SERVER_URL).toBeUndefined();
    expect(out.NODE_ENV).toBeUndefined();
    expect(out.PATH).toBe("/home/user/.local/bin:/usr/bin:/opt/homebrew/bin");
  });

  test("leaves the pool's variables to ai-usage", () => {
    expect(out.ANTHROPIC_BASE_URL).toBe(env.ANTHROPIC_BASE_URL);
    expect(out.CODEX_POOL_AUTH_TOKEN).toBe("made-up");
    expect(out.HOME).toBe("/home/user");
  });

  test("looks on PATH first, then the standard folders, each once", () => {
    expect(
      candidates({ PATH: "/usr/bin:relative:/home/user/.local/bin" }, standardDirs("/home/user")),
    ).toEqual([
      "/usr/bin/ai-usage",
      "/home/user/.local/bin/ai-usage",
      "/home/user/bin/ai-usage",
      "/opt/homebrew/bin/ai-usage",
      "/usr/local/bin/ai-usage",
      "/home/linuxbrew/.linuxbrew/bin/ai-usage",
    ]);
  });
});

describe("allowed", () => {
  test.each([
    [["report", "--json"]],
    [["team", "join"]],
    [["uninstall"]],
    [["uninstall", "--forget", "--purge"]],
    [["relay", "set", "https://relay.example.com"]],
    [["cost", "confirm", "claude:ann@example.com"]],
    [["cost", "skip", "codex:ann@example.com", "still_paid"]],
    [["cost", "set", "claude:ann@example.com", "--price", "19.99", "--monthly"]],
    [["cost", "set", "claude:ann@example.com", "--yearly", "--renews", "2026-11-04"]],
  ])("runs %j", (args) => expect(allowed(args)).toBe(true));

  test.each([
    [["team", "join", "aiu-team-1:abc"]],
    [["report"]],
    [["uninstall", "--forget", "--forget"]],
    [["relay", "set", "file:///etc"]],
    [["cost", "set", "claude:ann@example.com"]],
    [["cost", "set", "claude:ann@example.com", "--price", "1; rm -rf ~"]],
    [["cost", "confirm", "hermes:ann"]],
    [["home", "add", "claude", "/tmp"]],
    [["sh", "-c", "id"]],
  ])("refuses %j", (args) => expect(allowed(args)).toBe(false));
});

describe("versions", () => {
  test("compares releases, and a build from source is newest", () => {
    expect(atLeast("v0.11.0", "v0.11.0")).toBe(true);
    expect(atLeast("v0.10.2", "v0.11.0")).toBe(false);
    expect(atLeast("v1.0.0", "v0.11.0")).toBe(true);
    expect(atLeast("devel", "v0.11.0")).toBe(true);
    expect(atLeast(null, "v0.11.0")).toBe(false);
  });
});

describe("messages", () => {
  test("reads ai-usage's own error, as the app does", () => {
    expect(
      errorMessage(
        "ai-usage: waiting for another run\nai-usage: nothing collected yet\n\nUsage: …",
      ),
    ).toBe("nothing collected yet");
    expect(errorMessage("brew noise\nai-usage: update failed\nsecond line")).toBe(
      "update failed\nsecond line",
    );
    expect(errorMessage("", "Homebrew's formula is behind\n")).toBe("Homebrew's formula is behind");
  });

  test("never lets a key through", () => {
    expect(redact("joined with aiu-team-1:made-up-key-for-tests ok")).toBe(
      "joined with aiu-team-… ok",
    );
  });

  test("an invite names a relay only when it is not the built-in one", () => {
    const key = "aiu-team-1:AAEC";
    expect(
      inviteMessage(key, { configured: "https://a.example", builtIn: "https://a.example" }),
    ).not.toContain("AI_USAGE_RELAY");
    const custom = inviteMessage(key, {
      configured: "https://relay.example.com",
      builtIn: "https://a.example",
    });
    expect(custom).toContain(
      "AI_USAGE_RELAY='https://relay.example.com' AI_USAGE_TEAM_KEY='aiu-team-1:AAEC' sh",
    );
    expect(custom.endsWith(key)).toBe(true);
  });
});

const probe = (over: Partial<Probe> = {}) =>
  ({
    platform: "darwin",
    arch: "arm64",
    uid: 501,
    user: "ann",
    macos: "15.1",
    bin: "/opt/homebrew/bin/ai-usage",
    aiHome: null,
    version: "v0.11.0",
    status: null,
    canUninstall: true,
    scheduleEntry: false,
    app: false,
    error: null,
    ...over,
  }) satisfies Probe;

const facts = (over: Partial<HostFacts> = {}) =>
  ({
    host: { status: "connected", type: "persistent" },
    bbPlatform: "darwin",
    probe: probe(),
    job: null,
    report: { ok: true, schemaMismatch: false, nothingCollected: false, error: null },
    ...over,
  }) satisfies HostFacts;

describe("phases", () => {
  const job = (status: "running" | "failed") => ({
    id: "j",
    hostId: "h",
    kind: "install" as const,
    status,
    startedAt: 0,
    endedAt: null,
    message: "",
    log: [],
  });

  test("each state of a machine", () => {
    expect(phaseOf(facts({ host: null }))).toBe("no-host");
    expect(phaseOf(facts({ host: { status: "disconnected", type: "persistent" } }))).toBe(
      "offline",
    );
    expect(phaseOf(facts({ probe: null }))).toBe("loading");
    expect(phaseOf(facts({ probe: probe({ platform: "win32" }) }))).toBe("unsupported");
    expect(phaseOf(facts({ probe: probe({ bin: null }), report: null }))).toBe("absent");
    expect(phaseOf(facts({ probe: probe({ bin: null }), job: job("running") }))).toBe("installing");
    expect(phaseOf(facts({ probe: probe({ bin: null }), job: job("failed") }))).toBe(
      "install-failed",
    );
    expect(
      phaseOf(
        facts({
          report: {
            ok: false,
            schemaMismatch: false,
            nothingCollected: true,
            error: "nothing collected yet",
          },
        }),
      ),
    ).toBe("needs-first-run");
    expect(
      phaseOf(facts({ report: null, probe: probe({ status: { install: { collected: false } } }) })),
    ).toBe("needs-first-run");
    expect(
      phaseOf(
        facts({
          report: { ok: false, schemaMismatch: true, nothingCollected: false, error: "schema" },
        }),
      ),
    ).toBe("schema-mismatch");
    expect(
      phaseOf(
        facts({
          report: { ok: false, schemaMismatch: false, nothingCollected: false, error: "boom" },
        }),
      ),
    ).toBe("error");
    expect(phaseOf(facts())).toBe("ready");
  });

  test("installs by itself only where nobody has to answer for it", () => {
    const absent = facts({ probe: probe({ bin: null }), report: null });
    expect(autoInstallable(absent, false)).toBe(true);
    expect(autoInstallable(absent, true)).toBe(false);
    expect(autoInstallable(facts(), false)).toBe(false);
    expect(autoInstallable({ ...absent, probe: probe({ bin: null, uid: 0 }) }, false)).toBe(false);
    expect(
      autoInstallable({ ...absent, probe: probe({ bin: null, scheduleEntry: true }) }, false),
    ).toBe(false);
    expect(
      autoInstallable(
        { ...absent, bbPlatform: "wsl", probe: probe({ bin: null, platform: "linux" }) },
        false,
      ),
    ).toBe(false);
    expect(
      autoInstallable({ ...absent, host: { status: "connected", type: "ephemeral" } }, false),
    ).toBe(false);
    expect(
      autoInstallable({ ...absent, host: { status: "disconnected", type: "persistent" } }, false),
    ).toBe(false);
  });
});

describe("jobs", () => {
  test("one job a machine, joined by a request for the same one", async () => {
    const events: string[] = [];
    const ended = new Map<string, () => void>();
    const end = (id: string) => new Promise<void>((resolve) => ended.set(id, resolve));
    const jobs = new Jobs({
      changed: (j) => {
        events.push(`${j.kind}:${j.status}`);
        if (j.status !== "running") ended.get(j.id)?.();
      },
      line: (_j, l) => events.push(l),
    });
    let finish: (message: string) => void = () => {};
    const a = jobs.start("h", "collect", (_job, log) => {
      log("reading");
      return new Promise<string>((done) => (finish = done));
    });
    expect(jobs.start("h", "collect", async () => "x").id).toBe(a.id);
    expect(() => jobs.start("h", "update", async () => "x")).toThrow(BusyError);
    expect(jobs.start("other", "update", async () => "x").hostId).toBe("other");
    const collected = end(a.id);
    finish("collected");
    await collected;
    expect(jobs.get(a.id)?.status).toBe("done");
    expect(jobs.get(a.id)?.message).toBe("collected");
    expect(jobs.get(a.id)?.log).toEqual(["reading"]);
    const b = jobs.start("h", "update", async () => {
      throw new Error("no network");
    });
    await end(b.id);
    expect(jobs.latest("h")?.id).toBe(b.id);
    expect(jobs.get(b.id)?.status).toBe("failed");
    expect(jobs.get(b.id)?.message).toBe("no network");
    expect(events).toContain("collect:running");
  });
});

const reading = (at: string, reset: string, percent: number, generated = at) => {
  const windows = [{ name: "7d", main: true, limits: true, resets_at: reset, percent }];
  const accounts = [
    { label: "ann@acme.dev", subscription: true, quota: { observed_at: at, windows } },
  ];
  const json = {
    schema_version: SCHEMA_VERSION,
    generated_at: generated,
    collector: { last_run_at: at },
    team: { providers: [{ provider: "codex", accounts }] },
  };
  return { code: 0, timedOut: false, stdout: "", message: "", json };
};

const quota = (r: unknown) =>
  left(limitingWindows(readReport(r).team.providers[0]!.accounts[0]!)[0]);

const flush = () => new Promise<void>((done) => setImmediate(done));

async function serve(ids: string[], run: (command: string, hostId: string) => Promise<unknown>) {
  const host = {
    experimental_onSignal() {},
    call: async (method: string, input: RunInput, { hostId }: { hostId: string }) =>
      method === "probe" ? probe() : run(input.args[0]!, hostId),
  };
  type Handlers = ExperimentalPluginRpcHandlersWithContext<typeof rpcContract>;
  let rpc!: Handlers;
  const machines = ids.map((id) => ({ id, name: id, status: "connected", type: "persistent" }));
  await plugin({
    sdk: {
      system: { config: async () => ({ primaryHostId: ids[0] }) },
      hosts: { list: async () => machines },
    },
    hosts: { experimental_client: () => host },
    rpc: {
      register: (_: unknown, handlers: Handlers) => {
        rpc = handlers;
      },
    },
    background: { service() {} },
    storage: { kv: { get: async () => undefined } },
    realtime: { publish() {} },
    log: { warn() {} },
    onDispose() {},
  } as unknown as BbPluginApi);
  const caller = { experimental_caller: { kind: "client" } } as const;
  return {
    state: (hostId: string, hash: string | null = null) => rpc.state({ hostId, hash }, caller),
    collect: (hostId: string) => rpc.collect({ hostId }, caller),
  };
}

test("a late report cannot undo a quota reset on the machine that collected", async () => {
  const nextReset = "2026-09-08T12:00:00Z";
  const run = "2026-09-01T12:00:03Z";
  const collected = reading(run, nextReset, 2, "2026-09-01T12:00:18Z");
  const old = reading("2026-09-01T11:59:58Z", "2026-09-01T12:00:00Z", 100);
  const polls = new Map([
    ["old", old],
    ["new", reading("2026-09-01T12:00:15Z", nextReset, 100)],
    ["same", reading(run, nextReset, 2)],
    ["other", old],
  ]);
  const release = Promise.withResolvers<void>();
  const { state, collect } = await serve([...polls.keys()], async (command, hostId) => {
    if (command === "collect") return collected;
    await release.promise;
    return polls.get(hostId);
  });

  for (const id of polls.keys()) expect((await state(id)).refreshing).toBe(true);
  for (const id of ["old", "new", "same"]) await collect(id);
  await flush();
  const fresh = await state("old");
  expect(quota(fresh.report)).toBe("98%");
  expect(quota((await state("new")).report)).toBe("98%");
  release.resolve();
  await flush();
  expect(quota((await state("old")).report)).toBe("98%");
  expect((await state("old", fresh.hash)).report).toBeNull();
  expect((await state("same")).hash).toBe(fresh.hash);
  expect(quota((await state("new")).report)).toBe("0%");
  expect(quota((await state("other")).report)).toBe("0%");
});

test("a machine that stops answering keeps its last quota, marked as an error until it answers", async () => {
  const at = Date.parse("2026-09-01T12:00:00Z");
  const reset = "2026-09-08T12:00:00Z";
  let answer = async () => reading("2026-09-01T12:00:00Z", reset, 100);
  const { state, collect } = await serve(["h"], () => answer());
  const poll = async (seconds: number) => {
    setSystemTime(at + seconds * 1000);
    await state("h");
    await flush();
    return state("h");
  };
  try {
    expect((await poll(0)).view.phase).toBe("ready");

    answer = () => Promise.reject(new Error("the machine did not answer"));
    const failed = await poll(60);
    expect(failed.view).toMatchObject({ phase: "error", error: "the machine did not answer" });
    expect(quota(failed.report)).toBe("0%");
    expect(failed.reportAt).toBe(at);

    answer = async () => reading("2026-09-01T12:02:00Z", reset, 2);
    const back = await poll(120);
    expect(back.view).toMatchObject({ phase: "ready", error: null });
    expect(quota(back.report)).toBe("98%");

    answer = () => Promise.reject(new Error("the machine did not answer"));
    await collect("h");
    await flush();
    expect((await state("h")).view.phase).toBe("error");

    const late = Promise.withResolvers<never>();
    answer = () => late.promise;
    setSystemTime(at + 180_000);
    await state("h");
    await flush();
    answer = async () => reading("2026-09-01T12:03:00Z", reset, 3);
    await collect("h");
    await flush();
    late.reject(new Error("the machine did not answer"));
    await flush();
    const after = await state("h");
    expect(after.view.phase).toBe("ready");
    expect(quota(after.report)).toBe("97%");
  } finally {
    setSystemTime();
  }
});

describe("installing", () => {
  test("never a second copy beside one the scheduler runs", () => {
    expect(installRefusal(probe({ bin: null }))).toBeNull();
    expect(installRefusal(probe())).toContain("already installed");
    expect(installRefusal(probe({ bin: null, scheduleEntry: true }))).toContain(
      "scheduler on this machine already runs an ai-usage",
    );
  });
});

describe("the team an install from Settings joins", () => {
  const machines = (
    m: Record<
      string,
      { bin: boolean; collected?: boolean; key?: string; relay?: string | null; fails?: boolean }
    >,
  ) =>
    ({
      hasAiUsage: async (id) => m[id]?.bin === true,
      collected: async (id) => m[id]?.collected === true,
      key: async (id) => {
        if (m[id]?.fails) throw new Error("did not answer");
        return `${m[id]?.key ?? ""}\n`;
      },
      relay: async (id) => ({
        configured: m[id]?.relay ?? "https://built-in.example",
        builtIn: "https://built-in.example",
      }),
    }) satisfies SourceMachine;

  test("no machine runs ai-usage: a team of its own", async () => {
    expect(await teamSource(["a", "b"], machines({ a: { bin: false } }))).toBeNull();
  });

  test("the first machine that gives its key, with its relay only when it is not the built-in one", async () => {
    const m = machines({
      a: { bin: true, collected: true, fails: true },
      b: { bin: true, collected: true, key: "aiu-team-1:made-up" },
    });
    expect(await teamSource(["a", "b"], m)).toEqual({ key: "aiu-team-1:made-up", relay: null });
    const custom = machines({
      b: {
        bin: true,
        collected: true,
        key: "aiu-team-1:made-up",
        relay: "https://relay.example.com",
      },
    });
    expect(await teamSource(["b"], custom)).toEqual({
      key: "aiu-team-1:made-up",
      relay: "https://relay.example.com",
    });
  });

  test("a machine that runs ai-usage but gives no key is an error, never a new team", async () => {
    await expect(
      teamSource(["a"], machines({ a: { bin: true, collected: false } })),
    ).rejects.toThrow(NoTeamError);
    await expect(
      teamSource(["a"], machines({ a: { bin: true, collected: true, fails: true } })),
    ).rejects.toThrow("did not answer");
    await expect(
      teamSource(["a"], machines({ a: { bin: true, collected: true, key: "" } })),
    ).rejects.toThrow(NoTeamError);
  });
});
