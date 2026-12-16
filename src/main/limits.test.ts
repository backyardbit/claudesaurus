import { describe, expect, it } from "vitest";
import {
  codexPlanLabel,
  decodeCodexIdToken,
  parseAntigravityLimits,
  parseClaudeLimits,
  parseCodexLimits,
  parseCursorLimits,
  parseGrokLimits,
} from "./limits";

describe("limits parsers", () => {
  const checkedAt = "2026-12-16T03:45:00.000Z";

  it("parses Claude OAuth usage with session, weekly, scoped models, spend, and reset credits", () => {
    const result = parseClaudeLimits(
      JSON.stringify({
        five_hour: { utilization: 42.4, resets_at: "2026-12-16T08:00:00Z" },
        seven_day: { utilization: 13.0, resets_at: "2026-12-20T13:00:00.283949+00:00" },
        limits: [
          {
            kind: "weekly_scoped",
            percent: 21,
            resets_at: "2026-12-20T13:00:00.284123+00:00",
            scope: { model: { display_name: "Fable" } },
          },
        ],
        extra_usage: { is_enabled: true, monthly_limit: 200, used_credits: 50 },
        cedar_ember: {
          eligible: true,
          next_grant_id: "g1",
          grants: [
            {
              id: "g1",
              type: "session",
              usable_now: true,
              resets_left: 2,
              ends_at: "2026-12-30T00:00:00Z",
            },
          ],
        },
      }),
      { email: "dev@example.com", plan: "Claude Max" },
      checkedAt,
    );

    expect(result.provider).toBe("claude");
    expect(result.plan).toBe("Claude Max");
    expect(result.email).toBe("dev@example.com");
    expect(result.windows).toEqual([
      {
        id: "five_hour",
        kind: "session",
        label: "Session",
        usedPercent: 42.4,
        windowDurationMins: 300,
        resetsAt: "2026-12-16T08:00:00.000Z",
      },
      {
        id: "seven_day",
        kind: "weekly",
        label: "Weekly",
        usedPercent: 13,
        windowDurationMins: 10080,
        resetsAt: "2026-12-20T13:00:00.283Z",
      },
      {
        id: "seven_day_fable",
        kind: "weekly",
        label: "Fable",
        usedPercent: 21,
        windowDurationMins: 10080,
        resetsAt: "2026-12-20T13:00:00.284Z",
      },
      {
        id: "monthly_spend",
        kind: "monthly",
        label: "Monthly spend",
        usedPercent: 25,
      },
    ]);
    expect(result.resetCredits?.availableCount).toBe(2);
    expect(result.resetCredits?.options?.[0]?.label).toBe("5-hour reset");
  });

  it("flags Claude zero spend cap when extra usage is enabled with $0 limit", () => {
    const result = parseClaudeLimits(
      JSON.stringify({
        seven_day: { utilization: 10, resets_at: "2026-12-20T13:00:00Z" },
        extra_usage: { is_enabled: true, monthly_limit: 0, used_credits: 0 },
      }),
      {},
      checkedAt,
    );
    expect(result.zeroSpendCap).toBe(true);
    expect(result.windows).toHaveLength(1);
  });

  it("parses Codex WHAM usage and sorts session before weekly", () => {
    const result = parseCodexLimits(
      JSON.stringify({
        email: "codex@example.com",
        plan_type: "prolite",
        rate_limit: {
          primary_window: {
            used_percent: 21,
            limit_window_seconds: 604800,
            reset_at: 1797892303,
          },
          secondary_window: {
            used_percent: 64,
            limit_window_seconds: 18000,
            reset_after_seconds: 7200,
          },
        },
        rate_limit_reset_credits: {
          available_count: 1,
          credits: [{ status: "available", expires_at: 1798500000 }],
        },
      }),
      {},
      checkedAt,
    );

    expect(result.plan).toBe("ChatGPT Pro 100 Subscription");
    expect(result.email).toBe("codex@example.com");
    expect(
      result.windows.map((w) => [w.kind, w.label, w.usedPercent, w.windowDurationMins]),
    ).toEqual([
      ["session", "Session", 64, 300],
      ["weekly", "Weekly", 21, 10080],
    ]);
    expect(result.resetCredits?.availableCount).toBe(1);
  });

  it("decodes Codex JWT payload safely", () => {
    const payload = Buffer.from(
      JSON.stringify({
        email: "user@example.com",
        "https://api.openai.com/auth": {
          chatgpt_plan_type: "plus",
          chatgpt_account_id: "acct_123",
        },
      }),
    ).toString("base64url");
    expect(decodeCodexIdToken(`hdr.${payload}.sig`)).toEqual({
      email: "user@example.com",
      planType: "plus",
      accountId: "acct_123",
    });
    expect(codexPlanLabel("plus")).toBe("ChatGPT Plus Subscription");
  });

  it("parses Antigravity usage JSON matching T3 Code labels", () => {
    const stdout = JSON.stringify({
      status: "SUCCESS",
      command: {
        name: "usage",
        data: {
          groups: [
            {
              name: "Gemini Models",
              buckets: [
                {
                  id: "gemini-weekly",
                  window: "weekly",
                  remaining_fraction: 0.48,
                  reset_time: "2026-12-20T03:46:48Z",
                },
                {
                  id: "gemini-5h",
                  window: "5h",
                  remaining_fraction: 0.6,
                  reset_time: "2026-12-16T08:02:25Z",
                },
              ],
            },
            {
              name: "Claude and GPT models",
              buckets: [
                {
                  id: "3p-weekly",
                  window: "weekly",
                  remaining_fraction: 1,
                  reset_time: "",
                },
              ],
            },
          ],
        },
      },
    });
    const result = parseAntigravityLimits(stdout, checkedAt);
    expect(result?.windows).toEqual([
      {
        id: "gemini-5h",
        kind: "session",
        label: "Session",
        usedPercent: 40,
        resetsAt: "2026-12-16T08:02:25.000Z",
        windowDurationMins: 300,
      },
      {
        id: "gemini-weekly",
        kind: "weekly",
        label: "Weekly",
        usedPercent: 52,
        resetsAt: "2026-12-20T03:46:48.000Z",
        windowDurationMins: 10080,
      },
      {
        id: "3p-weekly",
        kind: "weekly",
        label: "Claude and GPT weekly",
        usedPercent: 0,
        windowDurationMins: 10080,
      },
    ]);
  });

  it("parses Grok and Cursor billing limits", () => {
    const grok = parseGrokLimits(
      JSON.stringify({
        config: {
          creditUsagePercent: 35,
          currentPeriod: {
            type: "USAGE_PERIOD_TYPE_WEEKLY",
            start: "2026-12-10T00:00:00Z",
            end: "2026-12-17T00:00:00Z",
          },
        },
      }),
      "grok@example.com",
      checkedAt,
    );
    expect(grok?.windows[0]).toEqual({
      id: "subscription",
      kind: "weekly",
      label: "Weekly",
      usedPercent: 35,
      resetsAt: "2026-12-17T00:00:00.000Z",
      windowDurationMins: 10080,
    });

    const cursor = parseCursorLimits(
      JSON.stringify({
        billingCycleStart: Date.parse("2026-12-01T00:00:00Z"),
        billingCycleEnd: Date.parse("2027-01-01T00:00:00Z"),
        planUsage: {
          totalPercentUsed: 18,
          autoPercentUsed: 12,
          apiPercentUsed: 24,
        },
      }),
      checkedAt,
    );
    expect(cursor?.windows.map((w) => [w.label, w.usedPercent])).toEqual([
      ["Overall", 18],
      ["Cursor Models", 12],
      ["Other Models", 24],
    ]);
  });
});
