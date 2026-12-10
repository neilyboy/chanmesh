import collections
from bisect import bisect_right
import csv
import json
import pathlib
import re
import sys
import unicodedata
import zipfile

import pymupdf


def clean(value):
    return " ".join((value or "").split())


def norm(value):
    return " ".join(re.findall(r"[a-z0-9]+", unicodedata.normalize("NFKD", value).lower()))


def county_key(state, county):
    return norm(state), norm(county)


def table_rows(doc, indices):
    for i in indices:
        page = doc[i]
        for table in page.find_tables().tables:
            yield from ([clean(cell) for cell in row] for row in table.extract())


def station_rows(source, filename):
    doc = pymupdf.open(source / filename)
    for page in doc:
        rects = [i[1] for drawing in page.get_drawings() for i in drawing["items"] if i[0] == "re"]
        x_edges = sorted({round((r.x0 + r.x1) / 2, 1) for r in rects if r.width < 1 and r.height > 50})
        y_edges = sorted({round((r.y0 + r.y1) / 2, 1) for r in rects if r.height < 1 and r.width > 500})
        if len(x_edges) != 14 or len(y_edges) < 2:
            yield from table_rows(doc, [page.number])
            continue
        rows = [[[] for _ in range(13)] for _ in range(len(y_edges) - 1)]
        for x0, y0, x1, y1, word, *_ in sorted(page.get_text("words"), key=lambda w: (round(w[1]), w[0])):
            col = bisect_right(x_edges, (x0 + x1) / 2) - 1
            row = bisect_right(y_edges, (y0 + y1) / 2) - 1
            if 0 <= row < len(rows) and 0 <= col < 13:
                rows[row][col].append(word)
        yield from ([" ".join(cell) for cell in row] for row in rows)


def market_name(value):
    return {
        "Peoria-Bloomington": "Peoria–Bloomington",
        "Champaign & Springfield- Decatur": "Champaign–Springfield–Decatur",
        "Davenport-Rock Island- Moline": "Quad Cities",
        "San Francisco-Oak-San Jose": "San Francisco",
        "Dallas-Ft. Worth": "Dallas–Fort Worth",
        "Boston (Manchester)": "Boston",
        "Miami-Ft. Lauderdale": "Miami",
        "Seattle-Tacoma": "Seattle",
        "Washington, DC (Hagerstown, MD)": "Washington",
    }.get(value, value)


def main():
    source, output = map(pathlib.Path, sys.argv[1:3])
    market_report = pymupdf.open(source / "fcc.pdf")
    markets = {}
    for row in table_rows(market_report, range(1, 6)):
        if len(row) >= 2 and row[0] and row[1].isdecimal():
            markets[row[0]] = set()
    print("market list:", len(markets), flush=True)
    def market_key(name):
        name = norm(name)
        name = re.sub(r"\b(?:bch|wtrlo|oak|pnt|hstn)\b", lambda m: {
            "bch": "beach", "wtrlo": "waterloo", "oak": "oakland", "pnt": "point", "hstn": "houston",
        }[m[0]], name)
        return name.replace(" ", "")

    lookup = {market_key(m): m for m in markets}
    for alias, canonical in {
        "Santa Barbara-San Maria-San Luis Obispo": "Santa Barbara-Santa Maria- San Luis Obispo",
        "Cedar Rapids-Waterloo-Iowa & Dubuque": "Cedar Rapids-Waterloo-Iowa City & Dubuque",
        "Columbus-Tupelo-W Pnt-Hstn": "Columbus-Tupelo-West Point- Houston",
    }.items():
        if canonical in markets:
            lookup[market_key(alias)] = canonical
    def resolve(value):
        key = market_key(value)
        if key in lookup:
            return lookup[key]
        longer = [m for k, m in lookup.items() if len(key) >= 8 and (k.startswith(key) or key.startswith(k))]
        return longer[0] if len(longer) == 1 else None

    exact, unknown = {}, collections.Counter()
    for row in table_rows(market_report, range(6, 110)):
        if len(row) >= 4 and row[0] and row[1] and row[2] and re.fullmatch(r"[\d,]+", row[3]):
            dma = resolve(row[2])
            if not dma:
                unknown[row[2]] += 1
            else:
                exact[county_key(row[1], row[0])] = dma
    for row in table_rows(market_report, range(110, 123)):
        if len(row) >= 4 and (dma := resolve(row[0])) and row[1] and row[2] and re.fullmatch(r"[\d,]+", row[3]):
            exact[county_key(row[2], row[1])] = dma
    print("FCC counties:", len(exact), "unmatched report market names:", unknown)
    rows = list(csv.DictReader((source / "census.txt").open(encoding="utf-8-sig"), delimiter="|"))
    fips_order = "01 AL 02 AK 04 AZ 05 AR 06 CA 08 CO 09 CT 10 DE 11 DC 12 FL 13 GA 15 HI 16 ID 17 IL 18 IN 19 IA 20 KS 21 KY 22 LA 23 ME 24 MD 25 MA 26 MI 27 MN 28 MS 29 MO 30 MT 31 NE 32 NV 33 NH 34 NJ 35 NM 36 NY 37 NC 38 ND 39 OH 40 OK 41 OR 42 PA 44 RI 45 SC 46 SD 47 TN 48 TX 49 UT 50 VT 51 VA 53 WA 54 WV 55 WI 56 WY".split()
    name_order = "Alabama|Alaska|Arizona|Arkansas|California|Colorado|Connecticut|Delaware|District of Columbia|Florida|Georgia|Hawaii|Idaho|Illinois|Indiana|Iowa|Kansas|Kentucky|Louisiana|Maine|Maryland|Massachusetts|Michigan|Minnesota|Mississippi|Missouri|Montana|Nebraska|Nevada|New Hampshire|New Jersey|New Mexico|New York|North Carolina|North Dakota|Ohio|Oklahoma|Oregon|Pennsylvania|Rhode Island|South Carolina|South Dakota|Tennessee|Texas|Utah|Vermont|Virginia|Washington|West Virginia|Wisconsin|Wyoming".split("|")
    state_by_fips = dict(zip(fips_order[::2], zip(fips_order[1::2], name_order, strict=True), strict=True))
    counties, unmatched = {}, {}
    for row in rows:
        fips = row["GEOID_COUNTY_20"]
        if not fips or fips in counties:
            continue
        state = state_by_fips.get(fips[:2])
        if not state:
            continue
        name = row["NAMELSAD_COUNTY_20"]
        test = [name, name.replace("St.", "Saint"), name.replace("Saint", "St."), name.replace(" Municipality", " Borough"), name.replace(" City and Borough", " Borough")]
        match = next((exact[county_key(state[1], n)] for n in test if county_key(state[1], n) in exact), None)
        if match:
            counties[fips] = match
            markets[match].add(state[0])
        else:
            unmatched[fips] = name
    print("matched before station supplement:", len(counties), "missing sample:", list(unmatched.items())[:35], flush=True)
    stations = {}
    cities = collections.defaultdict(set)
    county_votes = collections.defaultdict(collections.Counter)
    for row in station_rows(source, "fcc-stations.pdf"):
        if len(row) != 13 or not row[2].isdecimal():
            continue
        county_dma, station_dma, _, call, service, network, city, state, county, county_state, *_ = row
        county_dma, station_dma = resolve(county_dma), resolve(station_dma)
        if county_dma and county and county_state:
            county_votes[county_key(county_state, county)][county_dma] += 1
        call = call.split("-")[0]
        if not station_dma or not re.fullmatch(r"[KW][A-Z]{2,3}", call) or service not in {"DT", "TV"}:
            continue
        network = {"THE CW": "CW", "UNI": "UNIVISION", "TEL": "TELEMUNDO"}.get(network, network)
        if network not in {"ABC", "NBC", "CBS", "FOX", "PBS", "CW", "ION", "UNIVISION", "TELEMUNDO", "UNIMAS", "ESTRELLATV"}:
            network = ""
        stations[call] = (station_dma, state, network or stations.get(call, ("", "", ""))[2])
        if city:
            cities[station_dma].add((state, city))
    for fips, name in unmatched.copy().items():
        state, state_name = state_by_fips[fips[:2]]
        votes = county_votes[county_key(state_name, name)]
        if len(votes) == 1:
            counties[fips] = dma = next(iter(votes))
            markets[dma].add(state)
            del unmatched[fips]
    if unmatched:
        pending = {norm(name) for name in unmatched.values()}
        for filename, reverse in [("fcc-low7.pdf", False), ("fcc-low8.pdf", True)]:
            doc = pymupdf.open(source / filename)
            subset = [page.number for page in doc if any(name in norm(page.get_text()) for name in pending)]
            for row in table_rows(doc, subset):
                if reverse:
                    row = [v for v in row if v]
                    if len(row) >= 3:
                        row = [row[1], row[2], row[0], *row[3:]]
                if len(row) >= 4 and (dma := resolve(row[2])) and row[0] and row[1] and norm(row[0]) in pending:
                    exact.setdefault(county_key(row[1], row[0]), dma)
        for fips, name in unmatched.copy().items():
            state, state_name = state_by_fips[fips[:2]]
            dma = exact.get(county_key(state_name, name))
            if not dma and state == "HI":
                dma = "Honolulu"
            if dma:
                counties[fips] = dma
                markets[dma].add(state)
                del unmatched[fips]
    by_zip = collections.defaultdict(collections.Counter)
    for row in rows:
        zip5, fips = row["GEOID_ZCTA5_20"], row["GEOID_COUNTY_20"]
        if zip5 and fips and fips[:2] in state_by_fips and row["AREALAND_PART"]:
            by_zip[zip5][counties.get(fips, "")] += int(row["AREALAND_PART"])
    zip5s = {z: areas.most_common(1)[0][0] for z, areas in by_zip.items() if areas.most_common(1)[0][0]}
    postal = collections.defaultdict(set)
    zip_candidates = collections.defaultdict(set)
    prefixes = collections.defaultdict(set)
    for z, dma in zip5s.items():
        prefixes[z[:3]].add(dma)
    state_fips_by_code = {code: f for f, (code, _) in state_by_fips.items()}
    with zipfile.ZipFile(source / "geonames.zip") as bundle:
        for line in bundle.read("US.txt").decode().splitlines():
            _, z, town, _, state, _, county, *_ = line.split("\t")
            state_fips = state_fips_by_code.get(state)
            dma = counties.get(state_fips + county) if county and state_fips else None
            dma = dma or zip5s.get(z)
            if not dma and len(prefixes[z[:3]]) == 1:
                guess = next(iter(prefixes[z[:3]]))
                if state in markets[guess]:
                    dma = guess
            if dma:
                zip_candidates[z].add(dma)
                postal[dma].add((state, town))
    for z, candidates in zip_candidates.items():
        if len(candidates) == 1:
            zip5s.setdefault(z, next(iter(candidates)))
    print("matched counties", len(counties), "remaining:", unmatched, "zips:", len(zip5s), "stations:", len(stations))
    print("unrepresented markets:", [dma for dma in markets if dma not in zip5s.values()])
    canonical = {dma: market_name(dma) for dma in markets}
    print("aliases from old list:", [dma for dma in markets if any(k in dma for k in ["San Francisco", "Dallas", "Davenport", "Champaign", "Peoria", "Miami", "Washington"])])
    market_data = [[canonical[dma], sorted(states), sorted(list(cities[dma]) + [("", dma)])] for dma, states in sorted(markets.items(), key=lambda i: canonical[i[0]])]
    index = {row[0]: i + 1 for i, row in enumerate(market_data)}
    zip_ranges = []
    for z, dma in sorted(zip5s.items()):
        i = index[canonical[dma]]
        z = int(z)
        if zip_ranges and zip_ranges[-1][2] == i and zip_ranges[-1][1] == z - 1:
            zip_ranges[-1][1] = z
        else:
            zip_ranges.append([z, z, i])
    with output.open("w", encoding="utf8") as out:
        out.write("// Code generated by generate-markets.py; DO NOT EDIT.\n\npackage main\n\nconst marketData = `\n")
        for kind, payload in [
            ("market", market_data),
            ("station", [[call, index[canonical[dma]], state, net] for call, (dma, state, net) in sorted(stations.items())]),
            ("zip", zip_ranges),
            ("town", [[index[canonical[dma]], state, town] for dma, aliases in sorted(postal.items()) for state, town in sorted(aliases)]),
        ]:
            for row in payload:
                out.write(kind + "\t" + json.dumps(row, ensure_ascii=False, separators=(",", ":")).replace("`", "\\u0060") + "\n")
        out.write("`\n")


if __name__ == "__main__":
    main()
