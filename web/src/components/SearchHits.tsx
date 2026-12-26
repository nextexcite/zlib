import { Link } from "react-router-dom";
import {
  isBookFavorited,
  useT,
  type Book,
  type FavoriteIDs,
  type Feed,
} from "../api";
import { BookCard, MatchNotice } from "./BookCard";
import { Button } from "./ui/button";

type Props = {
  data: Feed;
  view: string;
  favorites?: FavoriteIDs;
  select: (book: Book) => void;
  chooseCategory: (category: string) => void;
};

function editionSearch(book: Book) {
  const article = book.content_type === "article";
  const catalog = article ? "&type=article" : "";
  const term =
    article && book.doi
      ? "q=" + encodeURIComponent(book.doi)
      : "title=" + encodeURIComponent(book.name);
  return "/search?custom=1" + catalog + "&" + term;
}

export function SearchHits({
  data,
  view,
  favorites,
  select,
  chooseCategory,
}: Props) {
  const t = useT();
  if (data.entries?.length) {
    return (
      <ul className="grid gap-3">
        {data.entries.map((entry, i) => (
          <li
            className="wrap-anywhere rounded-xl border border-[var(--line)] bg-[var(--panel)] p-4"
            key={i}
          >
            {entry.category ? (
              <Button
                type="button"
                variant="outline"
                onClick={() => chooseCategory(entry.category!)}
              >
                {entry.name} · {entry.category}
              </Button>
            ) : (
              <>
                <h2>{entry.name}</h2>
                <p className="text-sm text-[var(--muted)]">
                  {[
                    entry.author,
                    entry.isbn,
                    entry.count &&
                      t(entry.count + " books", entry.count + " 本"),
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </p>
                {entry.description && (
                  <p className="mt-1 text-sm">{entry.description}</p>
                )}
              </>
            )}
          </li>
        ))}
      </ul>
    );
  }
  function books(items: Book[]) {
    return (
      <div className={"books " + view}>
        {items.map((b, i) =>
          b.id ? (
            <BookCard
              key={b.id + i}
              book={b}
              view={view}
              favorited={isBookFavorited(b.id, favorites, false)}
              onOpen={select}
            />
          ) : (
            <article
              key={i}
              className="wrap-anywhere grid content-start gap-2 rounded-xl border border-[var(--line)] bg-[var(--panel)] p-3"
            >
              <strong>{b.name}</strong>
              <MatchNotice match={b.match} />
              {b.content_type === "article" && (
                <small>
                  {[t("Article", "论文"), b.doi].filter(Boolean).join(" · ")}
                </small>
              )}
              <span className="text-sm text-[var(--muted)]">
                {[
                  b.authors?.join(", "),
                  b.publisher,
                  b.year,
                  b.extension,
                  b.language,
                  b.size,
                ]
                  .filter(Boolean)
                  .join(" · ")}
              </span>
              <Link
                className="text-sm text-[var(--accent-text)] underline"
                to={editionSearch(b)}
              >
                {b.content_type === "article" && b.doi
                  ? t("Find by DOI", "按 DOI 查找")
                  : t("Find by title", "按书名查找")}
              </Link>
            </article>
          ),
        )}
      </div>
    );
  }
  if (!data.catalogs?.length) return books(data.books);
  let offset = 0;
  return data.catalogs.map((group) => {
    const items = data.books.slice(offset, offset + group.count);
    offset += group.count;
    const name =
      group.type === "article" ? t("Articles", "论文") : t("Books", "图书");
    return (
      <section key={group.type} aria-label={name} className="mb-6">
        <h2 className="mb-3">
          {name} · {group.count}
        </h2>
        {group.unavailable ? (
          <p role="alert">
            {t(
              "This catalog could not be reached. Retry the search.",
              "此库暂时无法访问，请重试搜索。",
            )}
          </p>
        ) : items.length ? (
          books(items)
        ) : (
          <p className="text-[var(--muted)]">
            {t("No matches on this page.", "本页没有匹配项。")}
          </p>
        )}
      </section>
    );
  });
}
