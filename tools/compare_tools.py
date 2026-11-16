#!/usr/bin/env python3
"""多爬虫结果统一对比。

支持解析：
  - katana 的 jsonl（--jsonl 输出）
  - crawlergo 的 json（--output-json/--output-mode json）
  - basecrawler 的 jsonl
  - tanscan 的 /api/v1/scan/task/urls 响应

用法：
    python compare_tools.py --target http://127.0.0.1:18097 \
        katana_headless=katana_full.jsonl \
        katana_static=katana_static.jsonl \
        crawlergo=cg.json \
        tanscan=ts_urls.json \
        basecrawler=ac.jsonl
"""
import argparse
import json
import sys
import urllib.parse
import url_metrics
from url_contract import validate_rows


def norm(url, target):
    """归一化到「相对 target 的路径 + query」，便于跨工具比对。"""
    if not url or url.startswith("data:"):
        return None
    u = urllib.parse.urlsplit(url)
    if not u.netloc:
        return None
    if urllib.parse.unquote(u.path) == "/favicon.ico":
        return None
    base = urllib.parse.urlsplit(target)
    if u.netloc != base.netloc:
        return None
    path = u.path or "/"
    return path + (("?" + u.query) if u.query else "")


def strip_query(p):
    return p.split("?")[0]


def load_katana(path):
    out = []
    for line in open(path, encoding="utf-8"):
        line = line.strip()
        if not line.startswith("{"):
            continue
        try:
            rec = json.loads(line)
        except Exception:
            continue
        req = rec.get("request") or {}
        out.append({"url": req.get("endpoint"), "method": req.get("method")})
    return out


def load_crawlergo(path):
    d = json.load(open(path, encoding="utf-8"))
    return [{"url": r.get("url"), "method": r.get("method")}
            for r in (d.get("req_list") or [])]


def load_basecrawler(path):
    with open(path, encoding="utf-8-sig") as f:
        return validate_rows([json.loads(line) for line in f if line.strip()])


def load_jsowl(path):
    """Only documented URL populations; never treat sensitive findings as URLs."""
    with open(path, encoding="utf-8-sig") as f:
        report = json.load(f)
    if not isinstance(report, dict) or not all(field in report for field in ('endpoints', 'resources')):
        raise ValueError('jsowl report must contain endpoints and resources')
    rows = []
    for field in ("endpoints", "resources"):
        items = report[field]
        if items is None:
            items = []
        if not isinstance(items, list) or any(not isinstance(item, dict) or
                not isinstance(item.get('url'), str) for item in items):
            raise ValueError(f'jsowl {field} must be an array of records with string url fields')
        validate_rows(items)
        for item in items:
            rows.append(dict(item, source=item.get("source") or field,
                             **{"from": item.get("source_url", ""),
                                '_observed': bool(item.get('status_code')) or item.get('source') == 'cdp'}))
    return validate_rows(rows)


def discovery_edges(rows, target, source=None):
    """Preserve distinct evidence edges even when the destination is identical."""
    edges = set()
    for row in rows:
        destination = norm(row.get("url"), target)
        if not destination:
            continue
        origin = row.get("from") or row.get("referer") or ""
        if not origin:
            headers = row.get("request_headers") or {}
            for key, value in headers.items():
                if key.lower() == "referer":
                    origin = (value[0] if value else '') if isinstance(value, list) else value
                    break
        how = row.get("source") or ("runtime-request" if "request_headers" in row else "unknown")
        if source and source not in how:
            continue
        edges.add((destination, row.get("method") or "?", how, origin))
    return sorted(edges)


def load_tanscan(path):
    d = json.load(open(path, encoding="utf-8"))
    items = ((d.get("data") or {}).get("items")) or []
    return [{"url": it.get("url"), "method": it.get("method") or "GET"} for it in items]


LOADERS = {
    "katana": load_katana,
    "crawlergo": load_crawlergo,
    "basecrawler": load_basecrawler,
    "tanscan": load_tanscan,
    "jsowl": load_jsowl,
    "browcrawler": load_basecrawler,
}


def detect(path):
    if path.endswith(".jsonl"):
        with open(path, encoding="utf-8") as f:
            head = f.readline()
        return "crawlergo" if '"req_list"' in head else (
            "katana" if '"request"' in head else "basecrawler")
    return None


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--target", required=True)
    ap.add_argument("--show-sources", action="store_true", help="列出 URL、方法、来源类型及直接父来源（不推测完整调用链）")
    ap.add_argument("--source", help="按 source 子串筛选发现记录")
    ap.add_argument("--detailed", action="store_true", help="保留方法、query 与 hash，并区分实际请求；需 --expected")
    ap.add_argument("--expected", help="已知预期 URL 的 JSON 数组；仅此集合用于召回率计算")
    ap.add_argument("pairs", nargs="+", help="name=path")
    args = ap.parse_args()

    sets = {}
    meta = {}
    raw_rows = {}
    for pair in args.pairs:
        name, _, path = pair.partition("=")
        kind = None
        for k in LOADERS:
            if k in name:
                kind = k
                break
        if kind is None:
            kind = detect(path) or "basecrawler"
        rows = LOADERS[kind](path)
        raw_rows[name] = [r for r in rows if not args.source or args.source in (r.get('source') or '')]
        paths = {}
        edges = discovery_edges(rows, args.target, args.source)
        for p, method, _, _ in edges:
            paths.setdefault(strip_query(p), method)
        sets[name] = set(paths)
        meta[name] = {"rows": len(rows), "uniq": len(sets[name]), "kind": kind}
        if args.show_sources:
            print(f"\n{name} 来源证据（当前文件保留的信息）:")
            for p, method, source, origin in edges:
                print(f"  {method} {p} [{source}] <- {origin or '(未记录)'}")

    names = list(sets)
    allu = set().union(*sets.values()) if sets else set()

    print(f"目标: {args.target}")
    print(f"{'工具':<20}{'原始条数':>8}{'唯一路径':>9}{'独有':>7}{'占结果并集':>10}")
    print("-" * 58)
    for n in names:
        uniq = sets[n] - set().union(*(sets[m] for m in names if m != n))
        print(f"{n:<20}{meta[n]['rows']:>8}{meta[n]['uniq']:>9}{len(uniq):>7}"
              f"{meta[n]['uniq'] * 100 // max(len(allu), 1):>9}%")
    print(f"{'合并去重':<20}{'':>8}{len(allu):>9}")

    if args.expected:
        with open(args.expected, encoding="utf-8-sig") as f:
            expected = json.load(f)
        if not isinstance(expected, list) or not expected or not all(isinstance(u, str) or
                (isinstance(u, dict) and isinstance(u.get('url'), str)) for u in expected):
            ap.error("--expected 必须是非空 URL 字符串或 {url,method,kind} 对象数组")
        expected_paths = {strip_query(p) for u in expected
                          if (p := norm(urllib.parse.urljoin(args.target, u if isinstance(u, str) else u['url']), args.target))}
        if not expected_paths:
            ap.error("--expected 没有目标作用域内的有效 URL")
        print("\n已知预期路径召回（不代表全站召回；不区分 query、方法或是否实际请求）:")
        for name in names:
            hits = sets[name] & expected_paths
            print(f"  {name}: {len(hits)}/{len(expected_paths)} ({len(hits) / len(expected_paths):.1%})")
            print("    缺失: " + ", ".join(sorted(expected_paths - sets[name])))
        if args.detailed:
            for name in names:
                print(f"\n{name} 精细指标（observed 仅表示已记录请求/响应，不代表接口成功）:")
                print(json.dumps(url_metrics.evaluate(raw_rows[name], expected, args.target), ensure_ascii=False, indent=2))
    elif args.detailed:
        ap.error('--detailed requires --expected')

    print("\n各工具独有（只有它拿到）：")
    for n in names:
        only = sorted(sets[n] - set().union(*[sets[m] for m in names if m != n]))
        print(f"  {n}: {len(only)}")
        for u in only:
            print(f"      {u}")

    print("\n覆盖率矩阵（✓=抓到）:")
    hdr = "  ".join(f"{n[:9]:>9}" for n in names)
    print(f"{'路径':<34}{hdr}")
    for u in sorted(allu):
        cells = "  ".join(f"{'✓' if u in sets[n] else '·':>9}" for n in names)
        print(f"{u:<34}{cells}")


if __name__ == "__main__":
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")
    main()
