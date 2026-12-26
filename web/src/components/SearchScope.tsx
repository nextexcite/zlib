import { useT } from "../api";
import {
  fieldFilters,
  isCatalog,
  searchTargets,
  targetOf,
  type SearchPatch,
} from "../lib/search";

type Props = { filters: URLSearchParams; edit: (patch: SearchPatch) => void };

export function SearchScope({
  filters,
  edit,
  select,
}: Props & { select: (target: string) => void }) {
  const t = useT();
  const target = targetOf(filters);
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm">
      <label className="flex min-w-0 items-center gap-2">
        <span className="shrink-0 font-semibold text-[var(--muted)]">
          {t("Search in", "搜索范围")}
        </span>
        <select
          name="target"
          className="sort-order min-w-0"
          value={target}
          onChange={(e) => select(e.target.value)}
        >
          {searchTargets.map(([key, en, cn]) => (
            <option key={key} value={key}>
              {t(en, cn)}
            </option>
          ))}
        </select>
      </label>
      {isCatalog(target) && (
        <label className="check">
          <input
            type="checkbox"
            checked={filters.get("scope") === "website"}
            onChange={(e) =>
              edit({ scope: e.target.checked ? "website" : null, count: null })
            }
          />
          {t("Use website search", "使用网站搜索")}
        </label>
      )}
      {target === "fulltext" && (
        <label className="check">
          <input
            type="checkbox"
            checked={filters.get("phrase") === "true"}
            onChange={(e) => edit({ phrase: e.target.checked ? "true" : null })}
          />
          {t("Match a phrase (two or more words)", "匹配短语（至少两个词）")}
        </label>
      )}
      {target === "category" && (
        <>
          <label className="flex items-center gap-2">
            <span className="shrink-0">{t("Category ID", "分类编号")}</span>
            <input
              name="category"
              type="text"
              inputMode="numeric"
              pattern="[1-9][0-9]{0,8}"
              className="max-w-24"
              required
              value={filters.get("category") || ""}
              onChange={(e) => edit({ category: e.target.value })}
            />
          </label>
          <button
            type="button"
            className="pill-btn"
            onClick={() => select("categories")}
          >
            {t("Browse categories", "浏览分类")}
          </button>
        </>
      )}
      {target === "categories" && (
        <span className="text-[var(--muted)]">
          {t(
            "Search by name or leave blank to list all categories.",
            "输入分类名称，或留空查看全部分类。",
          )}
        </span>
      )}
      {(target === "alerts" || target === "uploads") && (
        <span className="text-[var(--muted)]">
          {t(
            "Filters one account page at a time. No changes are made.",
            "仅筛选当前账号页面，不会更改记录。",
          )}
        </span>
      )}
    </div>
  );
}

export function SearchFields({ filters, edit }: Props) {
  const t = useT();
  return (
    <div className="adv-filter-section">
      <div className="adv-grid-2">
        {fieldFilters.map(([key, en, cn]) => (
          <label key={key} className="grid min-w-0 gap-1 text-sm">
            {t(en, cn)}
            <input
              name={key}
              type="text"
              autoComplete="off"
              value={filters.get(key) || ""}
              onChange={(e) => edit({ [key]: e.target.value })}
            />
          </label>
        ))}
      </div>
      <label className="check">
        <input
          type="checkbox"
          checked={filters.get("strict") === "true"}
          onChange={(e) => edit({ strict: e.target.checked ? "true" : null })}
        />
        {t(
          "Keep only matches verified in this page’s metadata",
          "仅保留本页元数据能核实的匹配项",
        )}
      </label>
    </div>
  );
}
