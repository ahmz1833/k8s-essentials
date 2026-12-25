import { expect, it } from "vitest"
import { daysUntil, usedShare } from "./format"

it("compares quantities in different units", () => {
  expect(usedShare("500m", "2")).toBe(0.25)
  expect(usedShare("512Mi", "1Gi")).toBe(0.5)
  expect(usedShare("1", "0")).toBe(0)
})

it("counts whole days", () => {
  const now = Date.parse("2026-01-01T12:00:00Z")
  expect(daysUntil("2026-01-03T00:00:00Z", now)).toBe(1)
  expect(daysUntil("2025-12-31T00:00:00Z", now)).toBeLessThan(0)
})
