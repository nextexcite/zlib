import type { Page } from "@playwright/test";
import { test, expect } from "./fixture";

test.use({
  launchOptions: { channel: process.env.ZLIB_BROWSER || undefined },
  locale: "en-US",
  reducedMotion: "reduce",
});

async function catalog(page: Page) {
  await page.route("**/api/v1/settings", async (route) => {
    if (route.request().method() !== "GET") return route.continue();
    const response = await route.fetch();
    await route.fulfill({
      json: { ...(await response.json()), signedIn: true },
    });
  });
  await page.route("**/api/v1/profile", (route) =>
    route.fulfill({ json: { name: "Reader" } }),
  );
  await page.route("**/api/v1/favorites/ids", (route) =>
    route.fulfill({ json: { added: [], hidden: [] } }),
  );
  const searches: Record<string, string>[] = [];
  await page.route("**/api/v1/books/search?*", (route) => {
    const params = Object.fromEntries(
      new URL(route.request().url()).searchParams,
    );
    searches.push(params);
    return route.fulfill({
      json: {
        books: [{ id: "17:fixture", name: params.q + " Atlas" }],
        page: Number(params.page),
        total_pages: 3,
      },
    });
  });
  return searches;
}

test("quick formats fit a narrow phone and the last choice remains operable", async ({
  page,
  signedIn: base,
}) => {
  const searches = await catalog(page);
  await page.setViewportSize({ width: 320, height: 640 });
  await page.goto(base + "/search?q=River");
  const formats = page.getByRole("button", { name: "TXT", exact: true });
  await expect(page.getByRole("article")).toBeVisible();
  await expect(formats).toBeInViewport({ ratio: 1 });
  await formats.click();
  await expect(formats).toHaveAttribute("aria-pressed", "true");
  await expect.poll(() => searches.at(-1)?.format).toBe("txt");
});

test("quick filters submit the visible query once and Back restores the original search", async ({
  page,
  signedIn: base,
}) => {
  const searches = await catalog(page);
  const original = base + "/search?q=River&language=english&page=2";
  await page.goto(original);
  const query = page.getByLabel("Search query");
  const epub = page.getByRole("button", { name: "EPUB", exact: true });
  await expect(
    page.getByRole("article", { name: "River Atlas" }),
  ).toBeVisible();
  await query.fill("Coast");
  await epub.click();
  await expect.poll(() => searches.length).toBe(2);
  expect(searches[1]).toMatchObject({
    q: "Coast",
    format: "epub",
    language: "english",
    page: "1",
  });
  await expect(
    page.getByRole("article", { name: "Coast Atlas" }),
  ).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL(original);
  await expect(query).toHaveValue("River");
  await expect(epub).toHaveAttribute("aria-pressed", "false");
  await expect(
    page.getByRole("article", { name: "River Atlas" }),
  ).toBeVisible();
});

test("advanced edits are one search and one history entry, including sort and year presets", async ({
  page,
  signedIn: base,
}) => {
  const searches = await catalog(page);
  const original = base + "/search?q=River&advanced=1&page=2&format=pdf";
  await page.goto(original);
  const query = page.getByLabel("Search query");
  const panel = page.locator(".adv-filters-panel");
  const button = (name: string) =>
    panel.getByRole("button", { name, exact: true });
  await expect(
    page.getByRole("article", { name: "River Atlas" }),
  ).toBeVisible();
  await query.fill("Coast");
  await button("EPUB").click();
  await button("English").click();
  await button("2010–2019").click();
  await page.getByLabel("Exact phrase match").check();
  await page.getByLabel("Sort order").selectOption("popular");
  await button("50").click();
  await page.getByLabel("To year").fill("2009");
  await button("Apply filters").click();
  await expect(page.getByRole("alert")).toContainText("From year");
  expect(searches).toHaveLength(1);
  await expect(page).toHaveURL(original);
  await expect(
    page.getByRole("status").filter({ hasText: "River" }),
  ).toBeVisible();
  await page.getByLabel("To year").fill("2020");
  await button("Apply filters").click();
  await expect(
    page.getByRole("article", { name: "Coast Atlas" }),
  ).toBeVisible();
  expect(searches).toHaveLength(2);
  expect(searches[1]).toEqual({
    q: "Coast",
    page: "1",
    format: "pdf,epub",
    language: "english",
    from: "2010",
    to: "2020",
    exact: "true",
    order: "popular",
    count: "50",
  });
  await page.goBack();
  await expect(page).toHaveURL(original);
  await expect(query).toHaveValue("River");
  await expect(button("PDF")).toHaveAttribute("aria-pressed", "true");
  await expect(button("EPUB")).toHaveAttribute("aria-pressed", "false");
  await expect(page.getByLabel("From year")).toHaveValue("");
  await expect(page.getByLabel("Exact phrase match")).not.toBeChecked();
});

test("Reset and panel toggles preserve the edited query until Search", async ({
  page,
  signedIn: base,
}) => {
  const searches = await catalog(page);
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto(base + "/search?q=River&language=english&advanced=1");
  const query = page.getByLabel("Search query");
  const button = (name: string) =>
    page.getByRole("button", { name, exact: true });
  await expect(
    page.getByRole("article", { name: "River Atlas" }),
  ).toBeVisible();
  await query.fill("Coast");
  await button("Reset").click();
  await expect(button("2020+")).toBeVisible();
  await button("2020+").click();
  await button("Filters").click();
  await button("Filters").click();
  await expect(query).toHaveValue("Coast");
  await expect(page.getByLabel("From year")).toHaveValue("2020");
  await expect(button("Any language")).toHaveAttribute("aria-pressed", "true");
  expect(searches).toHaveLength(1);
  await button("Search").click();
  await expect(
    page.getByRole("article", { name: "Coast Atlas" }),
  ).toBeVisible();
  expect(searches).toHaveLength(2);
  expect(searches[1]).toMatchObject({ q: "Coast", language: "", from: "2020" });
});

function pauseWrite() {
  let release!: () => void;
  const pending = new Promise<void>((resolve) => {
    release = resolve;
  });
  return { pending, release };
}

test("saving defaults and toggling the theme wait for each other without losing edits", async ({
  page,
  signedIn: base,
}) => {
  const searches = await catalog(page);
  const theme = pauseWrite();
  const defaults = pauseWrite();
  await page.route(/\/api\/v1\/settings(\/theme)?$/, async (route) => {
    if (route.request().method() === "PATCH") await theme.pending;
    if (route.request().method() === "PUT") await defaults.pending;
    await route.fallback();
  });
  await page.emulateMedia({ colorScheme: "light" });
  await page.goto(base + "/search?q=River&advanced=1");
  const query = page.getByLabel("Search query");
  const save = page.getByRole("button", { name: "Save as default" });
  const toggle = page.getByRole("button", { name: /Switch to .* mode/ });
  const year = page.getByLabel("From year");
  await expect(
    page.getByRole("article", { name: "River Atlas" }),
  ).toBeVisible();
  try {
    await query.fill("Coast");
    await year.fill("2019");
    await toggle.click();
    await expect(save).toBeDisabled();
    await page
      .locator(".adv-filters-panel")
      .getByRole("button", { name: "EPUB" })
      .click();
    theme.release();
    await expect(save).toBeEnabled();
    await save.click();
    await expect(toggle).toBeDisabled();
    await expect(save).toBeDisabled();
    await year.fill("2023");
    defaults.release();
    await expect(page.getByText("Search defaults saved")).toBeVisible();
    await expect(toggle).toBeEnabled();
    await expect(save).toBeEnabled();
    await expect(query).toHaveValue("Coast");
    await expect(year).toHaveValue("2023");
    expect(searches).toHaveLength(1);
    await page.goto(base + "/search?q=Bay");
    await expect(
      page.getByRole("article", { name: "Bay Atlas" }),
    ).toBeVisible();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
    expect(searches.at(-1)).toMatchObject({
      q: "Bay",
      format: "epub",
      from: "2019",
    });
  } finally {
    theme.release();
    defaults.release();
  }
});

test("field-only dual search groups catalogs, signals partial results and preserves a sparse page", async ({
  page,
  signedIn: base,
}) => {
  await catalog(page);
  const calls: URLSearchParams[] = [];
  await page.route("**/api/v1/books/search?*", (route) => {
    const params = new URL(route.request().url()).searchParams;
    calls.push(params);
    const second = params.get("page") === "2";
    return route.fulfill({
      json: {
        books: second
          ? []
          : [
              { id: "1:fixture", name: "Sky Atlas", content_type: "book" },
              {
                id: "2:fixture",
                name: "Sky Survey",
                content_type: "article",
                doi: "10.1234/example",
                match: "possible_partial",
              },
            ],
        catalogs: [
          { type: "book", count: second ? 0 : 1, total_pages: 3 },
          {
            type: "article",
            count: second ? 0 : 1,
            total_pages: 1,
            unavailable: second,
          },
        ],
        page: second ? 2 : 1,
        total_pages: 3,
        filtered: second ? 2 : 0,
      },
    });
  });
  await page.goto(base + "/search?advanced=1");
  await page
    .getByRole("combobox", { name: "Search in", exact: true })
    .selectOption("both");
  await page.getByLabel("Title", { exact: true }).fill("Sky");
  await page.getByLabel("Author", { exact: true }).fill("Writer");
  await page.getByLabel("Publisher", { exact: true }).fill("Example");
  await page.getByLabel("Exclude words or formats").fill("draft epub");
  await page.getByLabel("More languages").selectOption("traditional chinese");
  await page.getByRole("button", { name: "CBZ", exact: true }).click();
  await page.getByRole("button", { name: "Apply filters" }).click();
  await expect(
    page.getByRole("region", { name: "Books", exact: true }),
  ).toContainText("Sky Atlas");
  const articles = page.getByRole("region", { name: "Articles", exact: true });
  await expect(articles).toContainText("10.1234/example");
  await expect(articles).toContainText("Possible partial match");
  expect(calls).toHaveLength(1);
  expect(Object.fromEntries(calls[0])).toMatchObject({
    q: "",
    type: "both",
    title: "Sky",
    author: "Writer",
    publisher: "Example",
    exclude: "draft epub",
    language: "traditional chinese",
    format: "cbz",
  });
  await page.getByRole("button", { name: "Next page" }).click();
  await expect(articles.getByRole("alert")).toBeVisible();
  await expect(page.getByText(/2 hidden by strict checks/)).toBeVisible();
  expect(calls.at(-1)?.get("title")).toBe("Sky");
  await page.goBack();
  await expect(articles).toContainText("Sky Survey");
});

test("phrase validation and category selection never fall back to a generic search", async ({
  page,
  signedIn: base,
}) => {
  await catalog(page);
  const calls: URLSearchParams[] = [];
  await page.route("**/api/v1/books/search?*", (route) => {
    const params = new URL(route.request().url()).searchParams;
    calls.push(params);
    return route.fulfill({
      json: {
        books:
          params.get("scope") === "categories"
            ? []
            : [
                {
                  id: "",
                  name: "Read-only edition",
                  authors: ["Writer"],
                  match: "partial",
                },
              ],
        entries:
          params.get("scope") === "categories"
            ? [{ name: "Arts", category: "42" }]
            : [],
        page: 1,
        total_pages: 1,
      },
    });
  });
  await page.setViewportSize({ width: 320, height: 640 });
  await page.goto(base + "/search");
  const scope = page.getByRole("combobox", { name: "Search in", exact: true });
  const query = page.getByLabel("Search query");
  const submit = page.getByRole("button", { name: "Search", exact: true });
  await scope.selectOption("fulltext");
  await page.getByLabel(/Match a phrase/).check();
  await query.fill("blue");
  await submit.click();
  await expect(page.getByRole("alert")).toContainText("two words");
  expect(calls).toHaveLength(0);
  await query.fill("blue sky");
  await submit.click();
  const byTitle = page.getByRole("link", { name: "Find by title" });
  await expect(byTitle).toBeVisible();
  await expect(byTitle).toHaveAttribute(
    "href",
    "/search?custom=1&title=Read-only%20edition",
  );
  await expect(page.getByText("Partial match", { exact: true })).toBeVisible();
  expect(Object.fromEntries(calls[0])).toMatchObject({
    q: "blue sky",
    scope: "fulltext",
    phrase: "true",
    count: "50",
  });
  await scope.selectOption("categories");
  await submit.click();
  await page.getByRole("button", { name: "Arts · 42" }).click();
  await expect(page.getByLabel("Category ID")).toHaveValue("42");
  await expect(query).toBeFocused();
  await query.fill("blue");
  await submit.click();
  await expect.poll(() => calls.at(-1)?.get("category")).toBe("42");
  expect(calls.at(-1)?.get("scope")).toBe("category");
  expect(calls.at(-1)?.has("phrase")).toBe(false);
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
    .toBeLessThanOrEqual(320);
});

test("website catalog preserves exclusions and offers a DOI lookup for a read-only paper", async ({
  page,
  signedIn: base,
}) => {
  const apiCalls = await catalog(page);
  const calls: URLSearchParams[] = [];
  await page.route("**/api/v1/books/search?*", (route) => {
    const params = new URL(route.request().url()).searchParams;
    if (params.get("scope") !== "website") return route.fallback();
    calls.push(params);
    return route.fulfill({
      json: {
        books: [
          {
            id: "",
            name: "Sky report",
            content_type: "article",
            doi: "10.1234/sky+1",
          },
        ],
        page: 1,
        total_pages: 1,
      },
    });
  });
  await page.goto(
    base +
      "/search?custom=1&exclude=draft&exclude=notes&title=Sky&scope=website",
  );
  const website = page.getByLabel("Use website search");
  await expect(website).toBeChecked();
  await page
    .getByRole("combobox", { name: "Search in", exact: true })
    .selectOption("article");
  await page.getByRole("button", { name: "Search", exact: true }).click();
  await expect.poll(() => calls.at(-1)?.get("type")).toBe("article");
  expect(Object.fromEntries(calls.at(-1)!)).toMatchObject({
    title: "Sky",
    exclude: "draft notes",
    scope: "website",
    count: "50",
  });
  await page.getByRole("link", { name: "Find by DOI" }).click();
  await expect.poll(() => apiCalls.at(-1)?.q).toBe("10.1234/sky+1");
  expect(apiCalls.at(-1)?.type).toBe("article");
  await expect(website).not.toBeChecked();
});

test("article search, explicit format choices and strict metadata survive navigation", async ({
  page,
  signedIn: base,
}) => {
  const calls = await catalog(page);
  await page.goto(base + "/search?type=article&q=Sky&advanced=1");
  await expect(page.getByRole("article", { name: "Sky Atlas" })).toBeVisible();
  expect(calls[0]).toMatchObject({ type: "article", format: "" });
  await page.getByLabel(/Keep only matches/).check();
  await page.getByRole("button", { name: "PDF", exact: true }).click();
  await page.getByRole("button", { name: "Apply filters" }).click();
  await expect.poll(() => calls.at(-1)?.strict).toBe("true");
  expect(calls.at(-1)).toMatchObject({ type: "article", format: "pdf" });
  await page.getByRole("button", { name: "Next page" }).click();
  await expect.poll(() => calls.at(-1)?.page).toBe("2");
  expect(calls.at(-1)).toMatchObject({
    type: "article",
    strict: "true",
    format: "pdf",
  });
});
