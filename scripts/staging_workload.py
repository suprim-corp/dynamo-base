#!/usr/bin/env python3
"""Run an authenticated API workload against a staging server and record
latencies and counts as JSON. Uses only the Python standard library."""
import json
import statistics
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

BASE, EMAIL, PASSWORD, OUT, RUN_ID = sys.argv[1:6]


def request(method, path, body=None, token=None, timeout=60):
    data = None
    headers = {}
    if body is not None:
        data = json.dumps(body).encode()
        headers["Content-Type"] = "application/json"
    if token:
        headers["Authorization"] = token
    req = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
    start = time.perf_counter()
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            raw = resp.read()
            elapsed = time.perf_counter() - start
            return resp.status, json.loads(raw) if raw else {}, elapsed
    except urllib.error.HTTPError as err:
        raw = err.read()
        elapsed = time.perf_counter() - start
        try:
            payload = json.loads(raw)
        except Exception:
            payload = {"raw": raw.decode(errors="replace")}
        return err.code, payload, elapsed


def summary(values):
    if not values:
        return {"count": 0}
    ordered = sorted(values)
    idx = min(len(ordered) - 1, max(0, int(round(0.95 * (len(ordered) - 1)))))
    return {
        "count": len(values),
        "avg_ms": round(statistics.mean(values) * 1000, 2),
        "p50_ms": round(statistics.median(values) * 1000, 2),
        "p95_ms": round(ordered[idx] * 1000, 2),
        "max_ms": round(max(values) * 1000, 2),
    }


def expect(ok_statuses, status, payload, label):
    if status not in ok_statuses:
        raise SystemExit(f"{label} failed: status={status} body={payload}")


status, auth, _ = request("POST", "/api/collections/_superusers/auth-with-password", {
    "identity": EMAIL,
    "password": PASSWORD,
})
expect({200}, status, auth, "superuser login")
token = auth["token"]

authors_collection = f"stg_authors_{RUN_ID}"
books_collection = f"stg_books_{RUN_ID}"
for payload in [
    {
        "name": authors_collection,
        "type": "base",
        "fields": [{"name": "name", "type": "text", "required": True, "indexed": True}],
        "listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
    },
    {
        "name": books_collection,
        "type": "base",
        "fields": [
            {"name": "title", "type": "text", "required": True},
            {"name": "rank", "type": "number", "indexed": True},
            {"name": "note", "type": "text"},
            {"name": "author", "type": "relation", "collectionId": authors_collection, "maxSelect": 1, "cascadeDelete": True},
        ],
        "listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
    },
]:
    status, body, _ = request("POST", "/api/collections", payload, token)
    expect({200, 400}, status, body, f"create collection {payload['name']}")

author_latencies = []
status, author, elapsed = request("POST", f"/api/collections/{authors_collection}/records", {"name": "Ada"}, token)
expect({200}, status, author, "create author")
author_latencies.append(elapsed)

create_latencies = []
for i in range(40):
    payload = {
        "title": f"Book {i}",
        "rank": i + 1,
        "note": f"note-{i}-{RUN_ID}",
        "author": author["id"],
    }
    if i == 0:
        payload["id"] = "stgrestore00001"
    status, rec, elapsed = request("POST", f"/api/collections/{books_collection}/records", payload, token)
    expect({200}, status, rec, f"create book {i}")
    create_latencies.append(elapsed)

indexed_latencies = []
for _ in range(5):
    query = urllib.parse.urlencode({
        "filter": "rank >= 10 && rank <= 30",
        "sort": "rank",
        "perPage": "50",
    })
    status, listing, elapsed = request("GET", f"/api/collections/{books_collection}/records?{query}", token=token)
    expect({200}, status, listing, "indexed filter/sort")
    if listing.get("totalItems") != 21:
        raise SystemExit(f"indexed filter returned {listing.get('totalItems')} items, want 21")
    indexed_latencies.append(elapsed)

join_latencies = []
for _ in range(5):
    query = urllib.parse.urlencode({
        "filter": f'author.name = "Ada"',
        "expand": "author",
        "perPage": "50",
    })
    status, listing, elapsed = request("GET", f"/api/collections/{books_collection}/records?{query}", token=token)
    expect({200}, status, listing, "join filter/expand")
    if listing.get("totalItems") != 40:
        raise SystemExit(f"join filter returned {listing.get('totalItems')} items, want 40")
    join_latencies.append(elapsed)

scan_latencies = []
for _ in range(3):
    query = urllib.parse.urlencode({
        "filter": f'note ~ "note-2-{RUN_ID}"',
        "perPage": "50",
    })
    status, listing, elapsed = request("GET", f"/api/collections/{books_collection}/records?{query}", token=token)
    expect({200}, status, listing, "unindexed scan")
    if listing.get("totalItems") != 1:
        raise SystemExit(f"unindexed scan returned {listing.get('totalItems')} items, want 1")
    scan_latencies.append(elapsed)

page_latencies = []
for page in (1, 2, 3, 4):
    query = urllib.parse.urlencode({"page": str(page), "perPage": "10", "sort": "rank"})
    status, listing, elapsed = request("GET", f"/api/collections/{books_collection}/records?{query}", token=token)
    expect({200}, status, listing, "pagination")
    page_latencies.append(elapsed)

result = {
    "run_id": RUN_ID,
    "base_url": BASE,
    "author_create": summary(author_latencies),
    "book_create": summary(create_latencies),
    "indexed_filter_sort": summary(indexed_latencies),
    "join_filter_expand": summary(join_latencies),
    "unindexed_scan": summary(scan_latencies),
    "pagination": summary(page_latencies),
    "records": 40,
}
with open(OUT, "w") as fh:
    json.dump(result, fh, indent=2)
print(json.dumps(result, indent=2))
