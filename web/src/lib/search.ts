import { PAGE_SIZES, parseCsvList } from "./catalog";

export const fieldFilters = [
  ["title", "Title", "标题"],
  ["author", "Author", "作者"],
  ["publisher", "Publisher", "出版社"],
  ["exclude", "Exclude words or formats", "排除词或格式"],
] as const;

export const searchTargets = [
  ["book", "Books", "图书"],
  ["article", "Articles", "论文"],
  ["both", "Books and articles", "图书和论文"],
  ["fulltext", "Full text", "正文全文"],
  ["categories", "Browse categories", "浏览分类"],
  ["category", "Within a category", "分类内搜索"],
  ["booklists", "Public booklists", "公开书单"],
  ["requests", "Book requests", "求书"],
  ["my-requests", "My active requests", "我的求书"],
  ["uploads", "My uploads", "我的上传"],
  ["alerts", "My Z-Alerts", "我的 Z-Alerts"],
] as const;

export function targetOf(params: URLSearchParams) {
  const scope = params.get("scope");
  if (scope === "website") return params.get("type") || "book";
  if (scope && scope !== "catalog") return scope;
  if (params.get("category")) return "category";
  if (params.get("phrase") === "true") return "fulltext";
  return params.get("type") || "book";
}

export function isCatalog(target: string) {
  return ["book", "article", "both"].includes(target);
}

export function filterable(target: string) {
  return isCatalog(target) || target === "category" || target === "fulltext";
}

export function pageSize(params: URLSearchParams) {
  if (params.get("scope") === "website" || !isCatalog(targetOf(params)))
    return 50;
  const count = Number(params.get("count"));
  return PAGE_SIZES.find((size) => size === count) ?? 24;
}

export function searchLabel(params: URLSearchParams) {
  const terms = [(params.get("q") || "").trim()];
  for (const [key] of fieldFilters) {
    const value = params.get(key)?.trim();
    if (value) terms.push(key === "exclude" ? "-" + value : key + ":" + value);
  }
  return terms.filter(Boolean).join(" ");
}

export function searchRequest(params: URLSearchParams) {
  const request = new URLSearchParams({
    q: (params.get("q") || "").trim(),
    count: String(pageSize(params)),
    format: parseCsvList(params.get("format") || "").join(","),
    language: parseCsvList(params.get("language") || "").join(","),
    exact: String(params.get("exact") === "true"),
    order: params.get("order") || "",
  });
  for (const key of [
    "from",
    "to",
    "type",
    "scope",
    "category",
    "strict",
    "phrase",
    ...fieldFilters.map(([key]) => key),
  ]) {
    const value = params.get(key)?.trim();
    if (value) request.set(key, value);
  }
  return request.toString();
}

export type SearchPatch = Record<string, string | null>;

export function targetPatch(target: string): SearchPatch {
  const patch: SearchPatch = {
    type: isCatalog(target) && target !== "book" ? target : null,
    scope: isCatalog(target) ? null : target,
    category: null,
    phrase: null,
    count: null,
  };
  if (!filterable(target)) {
    Object.assign(patch, {
      format: null,
      language: null,
      order: null,
      exact: null,
      from: null,
      to: null,
    });
  }
  if (!filterable(target) || target === "fulltext") {
    patch.strict = null;
    for (const [key] of fieldFilters) patch[key] = null;
  }
  return patch;
}
