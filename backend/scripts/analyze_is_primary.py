#!/usr/bin/env python3
"""Export cross-base duplicate evidence without modifying the source database.

From the repository root:
  python backend/scripts/analyze_is_primary.py scan
  python backend/scripts/analyze_is_primary.py review --reviews decisions.json
  python backend/scripts/analyze_is_primary.py upgrade
  python backend/scripts/analyze_is_primary.py correct --corrections corrections.json
  python backend/scripts/analyze_is_primary.py refine-title --title-reviews title_reviews.json
  python backend/scripts/analyze_is_primary.py apply-audit --audit-report audit.json
  python backend/scripts/analyze_is_primary.py refine-separators
  python backend/scripts/analyze_is_primary.py prune-confirmed
  python backend/scripts/analyze_is_primary.py sync-confirmed

Review JSON is a list of {target_id, reference_id, decision, reason} objects.
Decisions are confirmed, uncertain, or rejected. Original item values are never
rewritten, including in the export: proposed_isPrimary lives in matches.
items contains all related original rows. A confirmed target retains only its
confirmed relationship; unconfirmed targets retain their review candidates.
"""

import argparse
import collections
import contextlib
import csv
import datetime as dt
import difflib
import hashlib
import json
import re
import sqlite3
import unicodedata
from dataclasses import dataclass
from pathlib import Path
from normalize_association_columns import association_column, has_legacy_columns, normalize_association_columns
from urllib.parse import unquote


TARGET_BASES = frozenset(('javfree', 'avsox'))
DATA_DIR = Path(__file__).resolve().parents[1] / 'data'
ALIASES = {
    'carib': 'caribbeancom', 'caribbean': 'caribbeancom',
    'caribbeancom': 'caribbeancom', '1pondo': '1pondo',
    'caribpr': 'caribbeancom-premium',
    'heyzo': 'heyzo', '10musume': '10musume',
    'paco': 'pacopacomama', 'pacopacomama': 'pacopacomama',
    'fc2': 'fc2', 'fc2ppv': 'fc2',
}
BRANDS = '|'.join(sorted(ALIASES, key=len, reverse=True))
BRAND_RE = re.compile(r'(?<![a-z0-9])(' + BRANDS + r')(?=[\W_]|\d|ppv|$)')
DATE_CODE_RE = re.compile(r'(?<!\d)(\d{6})[-_\s]+(\d{2,4})(?!\d)')
PART_RE = re.compile(r'\b(?:part|pt|disc|disk|vol|volume|sample|trailer|digest)\b|分割|総集編')
STOP_WORDS = frozenset(('the', 'and', 'with', 'for', 'from', 'this', 'that',
                        'video', 'movie', 'full', 'best', 'collection', 'xxx',
                        'hd', '4k', '1080p', '720p', 'ppv'))


def text(value):
    return unicodedata.normalize('NFKC', unquote(value or '')).casefold().strip()


def name_key(value):
    return re.sub(r'[\W_]+', '', text(value))


def matching_name_key(value):
    """Keep meaningful release-code separators in item-name comparisons."""
    return re.sub(r'[^\w-]+', '', text(value))


def date_code(match):
    return 'date:' + match.group(0)


def namespace(value):
    value = text(value)
    # The scraper's AVI label describes the format, not a different studio.
    if value.endswith('-avi') and name_key(value[:-4]) in ALIASES:
        value = value[:-4]
    return ALIASES.get(name_key(value), value)


def valid_date(value):
    if not value or value == '1970-01-01':
        return None
    try:
        return dt.date.fromisoformat(value[:10])
    except (ValueError, TypeError):
        return None


def tokens(value):
    """Lexical retrieval only; these tokens are not semantic decisions."""
    words = set(re.findall(r'[a-z][a-z0-9]{2,}', text(value))) - STOP_WORDS
    for segment in re.findall(r'[\u3040-\u30ff\u3400-\u9fff]{2,}', text(value)):
        words.update(segment[i:i+2] for i in range(len(segment)-1))
    return words


def tag_tokens(value):
    return {text(v) for v in (value or '').split(';') if text(v)}


def studio_date_name(row):
    """A studio followed only by MMDDYY is an incomplete date-based name."""
    match = re.fullmatch(r'([a-z][a-z0-9]*)[-_\s]+(\d{6})', text(row['name']))
    if not match:
        return False
    prefix = match.group(1)
    studio = namespace(row['category'])
    return prefix in ALIASES or any(
        mapped == studio and difflib.SequenceMatcher(None, prefix, alias).ratio() >= .8
        for alias, mapped in ALIASES.items()
    )


def title_codes(row):
    value = text(row['title'])
    codes = {date_code(m) for m in DATE_CODE_RE.finditer(value)}
    for m in re.finditer(r'(?<![a-z0-9])fc2[-_\s]*(?:ppv[-_\s]*)?(\d{4,10})(?!\d)', value):
        codes.add('fc2:'+m.group(1))
    for m in re.finditer(r'(?<![a-z0-9])heyzo[-_\s]*(?:hd[-_\s]*)?(\d{3,5})(?!\d)', value):
        codes.add('heyzo:'+m.group(1))
    # A domain suffix such as "1pondo.tv 02/01up" is not a catalog prefix.
    for m in re.finditer(r'(?<![a-z0-9.])([a-z]{2,12})[-_\s]+(\d{2,9})(?![a-z0-9])', value):
        prefix = m.group(1)
        if prefix not in ALIASES and prefix not in STOP_WORDS and prefix not in {'vol','volume','part','pt','disc','disk','file','no','ppv','off','ver','version'}:
            codes.add('catalog:'+prefix+':'+m.group(2))
    return sorted(codes)


def title_studios(row):
    value = text(row['title'])
    studios = {namespace(m.group(1)) for m in BRAND_RE.finditer(value)}
    if 'カリビアンコム' in value:
        studios.add('caribbeancom-premium' if 'プレミアム' in value else 'caribbeancom')
    for label, studio in (('一本道','1pondo'), ('天然むすめ','10musume'), ('パコパコママ','pacopacomama')):
        if label in value:
            studios.add(studio)
    return sorted(studios)


@dataclass(frozen=True)
class Identity:
    studio: str
    code: str
    explicit_studio: str
    category_studio: str
    subcategory_studio: str
    from_subcategory: bool
    variant: bool


def identity(row):
    original_name = text(row['name'])
    # A malformed historical row stores the complete name in subcategory.
    from_subcategory = not original_name and bool(row['subcategory'])
    value = original_name or text(row['subcategory'])
    brands = {namespace(m.group(1)) for m in BRAND_RE.finditer(value)}
    explicit = next(iter(brands)) if len(brands) == 1 else ''
    category = namespace(row['category'])
    subcategory = namespace(row['subcategory'])
    studio = explicit or (subcategory if category in ('tag', *TARGET_BASES) else category)
    code = ''
    fc2 = re.search(r'(?<![a-z0-9])fc2[-_\s]*(?:ppv[-_\s]*)?(\d{4,10})(?!\d)', value)
    dated = DATE_CODE_RE.search(value)
    heyzo = re.search(r'(?<![a-z0-9])heyzo[-_\s]*(?:hd[-_\s]*)?(\d{3,5})(?!\d)', value)
    if fc2:
        code = 'fc2:' + fc2.group(1)
    elif dated:
        code = date_code(dated)
    elif heyzo:
        code = 'heyzo:' + heyzo.group(1)
    elif studio == 'heyzo' and re.fullmatch(r'\d{3,5}', value):
        code = 'heyzo:' + value
    else:
        numbered = re.fullmatch(r'([a-z]{2,12})[-_\s]+(\d{2,9})', value)
        if numbered and not studio_date_name(row):
            code = 'catalog:' + numbered.group(1) + ':' + numbered.group(2)
    return Identity(studio, code, explicit, category, subcategory,
                    from_subcategory, len(brands) > 1 or bool(PART_RE.search(value)))


def pair_evidence(target, reference, ti, ri):
    td, rd = valid_date(target['date']), valid_date(reference['date'])
    common_tags = sorted(tag_tokens(target['tag']) & tag_tokens(reference['tag']))
    nt, nr = matching_name_key(target['name']), matching_name_key(reference['name'])
    shared_title = sorted(tokens(target['title']) & tokens(reference['title']))
    title_codes = {}
    for label, row in (('target', target), ('reference', reference)):
        title_row = dict(row, name=row['title'], subcategory='')
        title_codes[label + '_title_code'] = identity(title_row).code
    return {
        'target_identity': ti.__dict__, 'reference_identity': ri.__dict__,
        'normalized_name_equal': bool(nt) and nt == nr,
        'name_similarity': round(difflib.SequenceMatcher(None, nt, nr).ratio(), 4),
        'category_equal': bool(target['category']) and namespace(target['category']) == namespace(reference['category']),
        'subcategory_equal': bool(target['subcategory']) and namespace(target['subcategory']) == namespace(reference['subcategory']),
        'date_delta_days': (td-rd).days if td and rd else None,
        'common_tags': common_tags, 'shared_title_tokens': shared_title,
        **title_codes,
        'premium_hint': bool(re.search(r'プレミアム|caribpr|caribbean\w*\s+premium', text(target['title']))),
    }


def classify(target, reference, ti, ri, evidence):
    if ti.code and ri.code and ti.code != ri.code:
        return 'rejected', '完整作品编号不同，标题或标签相似不足以确认同一作品。'
    if ti.explicit_studio and ri.explicit_studio and ti.explicit_studio != ri.explicit_studio:
        return 'rejected', '名称中明确标注的作品来源不同。'
    if (ti.code and evidence['target_title_code'] and ti.code != evidence['target_title_code']) or (
        ri.code and evidence['reference_title_code'] and ri.code != evidence['reference_title_code']
    ):
        return 'uncertain', '名称与标题中的完整作品编号不一致，需结合标题、标签及日期复核。'
    if evidence['premium_hint'] and ri.studio == 'caribbeancom':
        return 'uncertain', '目标标题提到 Premium/プレミアム，需区分普通版和高级版的同号作品。'
    conflict = any(
        i.explicit_studio and i.category_studio not in ('', 'tag', *TARGET_BASES)
        and i.explicit_studio not in (i.category_studio, i.subcategory_studio)
        for i in (ti, ri)
    )
    if conflict or ti.from_subcategory or ti.variant or ri.variant:
        return 'uncertain', '名称可对应，但存在分类冲突、缺失名称或分段/合集标记，需语义复核。'
    if ti.code and ti.code == ri.code and ti.studio and ti.studio == ri.studio:
        return 'confirmed', '完整作品编号及所属来源一致；名称的大小写、站点前后缀和格式差异不改变作品身份。'
    return 'uncertain', '存在名称或辅助字段关联，尚不能确认同一作品。'


def find_matches(rows, include_title_fallback=True):
    targets = [r for r in rows if r['base'] in TARGET_BASES and r['isPrimary'] != 0]
    references = [r for r in rows if r['base'] not in TARGET_BASES]
    identities = {r['id']: identity(r) for r in rows}
    by_name, by_code, by_studio_code = (collections.defaultdict(list) for _ in range(3))
    by_studio_date = collections.defaultdict(list)
    lexical_index = collections.defaultdict(set)
    reference_map = {r['id']: r for r in references}
    for r in references:
        ident = identities[r['id']]
        if matching_name_key(r['name']):
            by_name[matching_name_key(r['name'])].append(r)
        if ident.code:
            by_code[ident.code].append(r)
            by_studio_code[(ident.studio, ident.code)].append(r)
        day = valid_date(r['date'])
        if day:
            by_studio_date[(ident.studio, day)].append(r)
        for token in tokens(r['name']) | tokens(r['title']) | tag_tokens(r['tag']):
            lexical_index[token].add(r['id'])

    matches = []
    for target in targets:
        ti = identities[target['id']]
        candidate_map = {r['id']: r for r in by_name.get(matching_name_key(target['name']), ())}
        if ti.code:
            same_studio = by_studio_code.get((ti.studio, ti.code), ())
            for r in same_studio or by_code.get(ti.code, ()):
                candidate_map[r['id']] = r
        # Without a complete code, retrieve by informative text plus studio/date.
        # Do not fuzzy-match different complete numeric codes.
        if not ti.code and not studio_date_name(target):
            title_identity = identity(dict(target, name=target['title'], subcategory=''))
            if title_identity.code:
                same_studio = by_studio_code.get((ti.studio, title_identity.code), ())
                for reference in same_studio or by_code.get(title_identity.code, ()):
                    candidate_map[reference['id']] = reference
            possible = set()
            query_tokens = tokens(target['name']) | tokens(target['title']) | tag_tokens(target['tag'])
            for token in query_tokens:
                ids = lexical_index.get(token, ())
                if len(ids) <= 300:
                    possible.update(ids)
            day = valid_date(target['date'])
            nearby = set()
            if day and ti.studio:
                for offset in range(-7, 8):
                    nearby.update(r['id'] for r in by_studio_date.get((ti.studio, day+dt.timedelta(days=offset)), ()))
            # Date alone is insufficient: still require a text/tag association.
            possible = possible & nearby if nearby else possible
            ranked = []
            for rid in possible:
                reference = reference_map[rid]
                ri = identities[rid]
                if ti.studio and ri.studio != ti.studio:
                    continue
                ev = pair_evidence(target, reference, ti, ri)
                if ev['name_similarity'] >= .72 or (
                    ev['date_delta_days'] is not None and abs(ev['date_delta_days']) <= 7
                    and (len(ev['shared_title_tokens']) >= 2 or ev['common_tags'])
                ):
                    ranked.append((ev['name_similarity'], ev['category_equal'],
                                   len(ev['common_tags']), len(ev['shared_title_tokens']), rid))
            for *_, rid in sorted(ranked, reverse=True)[:5]:
                candidate_map[rid] = reference_map[rid]

        pairs = []
        for reference in sorted(candidate_map.values(), key=lambda r: r['id']):
            ri = identities[reference['id']]
            ev = pair_evidence(target, reference, ti, ri)
            decision, reason = classify(target, reference, ti, ri, ev)
            pairs.append({'target_id': target['id'], 'reference_id': reference['id'],
                          'decision': decision, 'reason': reason, 'evidence': ev})
        # Multiple distinct reference IDs for one work require explicit review.
        if sum(p['decision'] != 'rejected' for p in pairs) > 1:
            for pair in pairs:
                if pair['decision'] == 'confirmed':
                    pair['decision'] = 'uncertain'
                    pair['reason'] = '同一目标对应多个参考项，需复核作品身份及参考来源。'
        matches.extend(pairs)
    if include_title_fallback:
        confirmed = {m['target_id'] for m in matches if m['decision']=='confirmed'}
        combined = {(m['target_id'],m['reference_id']):m for m in matches}
        for match in find_title_matches(rows, confirmed):
            combined[(match['target_id'],match['reference_id'])] = match
        matches = list(combined.values())
    return matches


def primary_rank(row, matched_code=None):
    ident = identity(row)
    complete = bool(ident.code) and (matched_code is None or ident.code==matched_code)
    base_rank = 1 if row['base']=='avsox' else 2 if row['base']=='javfree' else 0
    return (0 if complete else 1,base_rank,row['id'])


def title_reference_policy(evidence, target, candidates, reference, allowed):
    if not allowed:
        return
    code = evidence.get('matched_title_code')
    ranks = {r['id']:primary_rank(r,code) for r in candidates}
    best_rank = min(rank[:2] for rank in ranks.values())
    preferred = [rid for rid,rank in ranks.items() if rank[:2]==best_rank]
    evidence.update(aggregator_reference_allowed=True,
                    preferred_reference_id=preferred[0] if len(preferred)==1 else None,
                    preferred_reference_count=len(preferred),
                    primary_direction_valid=ranks[reference['id']]<primary_rank(target,code))


def find_title_matches(rows, confirmed_ids=(), aggregator_target_ids=()):
    confirmed_ids = set(confirmed_ids)
    aggregator_target_ids = set(aggregator_target_ids)
    by_studio_code = collections.defaultdict(list)
    by_code = collections.defaultdict(list)
    for row in rows:
        if row['base'] in TARGET_BASES and not aggregator_target_ids:
            continue
        ident = identity(row)
        if ident.code:
            by_studio_code[(ident.studio,ident.code)].append(row)
            by_code[ident.code].append(row)
    matches = []
    for target in rows:
        if target['base'] not in TARGET_BASES or target['isPrimary']==0 or target['id'] in confirmed_ids:
            continue
        codes = title_codes(target)
        if not codes:
            continue
        studios = title_studios(target)
        fallback_studio = identity(dict(target,name=target['title'],subcategory='')).studio
        candidates = {}
        for code in codes:
            if studios:
                references = [r for studio in studios for r in by_studio_code.get((studio,code),())]
            elif fallback_studio:
                references = by_studio_code.get((fallback_studio,code),())
            else:
                references = by_code.get(code,())
            for reference in references:
                if reference['id']!=target['id'] and (reference['base'] not in TARGET_BASES or target['id'] in aggregator_target_ids):
                    candidates[reference['id']] = reference
        ti = identity(target)
        for reference in sorted(candidates.values(),key=lambda r:r['id']):
            ri = identity(reference)
            ev = pair_evidence(target,reference,ti,ri)
            ev.update(match_basis='title_code',target_title_codes=codes,
                      title_studios=studios,title_studio=studios[0] if len(studios)==1 else fallback_studio,
                      matched_title_code=ri.code,title_reference_count=len(candidates),
                      name_title_code_disagreement=bool(ti.code) and ti.code!=ri.code)
            title_reference_policy(ev,target,list(candidates.values()),reference,target['id'] in aggregator_target_ids)
            reason = '标题完整编号匹配参考项名称；需结合来源、具体标题、标签及日期复核。'
            if len(codes)>1 or len(studios)>1 or len(candidates)>1:
                reason = '标题包含多个编号/来源或存在多重参考项，保留待复核。'
            matches.append(dict(target_id=target['id'],reference_id=reference['id'],
                                decision='uncertain',reason=reason,evidence=ev))
    matches.extend(find_title_text_matches(rows,confirmed_ids,aggregator_target_ids))
    return matches


def find_title_text_matches(rows, confirmed_ids=(), aggregator_target_ids=()):
    """Find a complete named episode/title with a shared performer and studio.

    This recovers titles such as a series' No.5 when the official item's name is
    a different date-based release code. All candidates still require review.
    """
    confirmed_ids = set(confirmed_ids)
    aggregator_target_ids = set(aggregator_target_ids)
    by_studio_tag = collections.defaultdict(dict)
    for reference in rows:
        if reference['base'] in TARGET_BASES and not aggregator_target_ids:
            continue
        key = name_key(reference['title'])
        if len(key)<8:
            continue
        studio = identity(reference).studio
        for tag in tag_tokens(reference['tag']):
            by_studio_tag[(studio,tag)][reference['id']] = (reference,key)
    matches = []
    for target in rows:
        ti = identity(target)
        if target['base'] not in TARGET_BASES or target['isPrimary']==0 or target['id'] in confirmed_ids or ti.code or title_codes(target):
            continue
        studios = title_studios(target)
        if len(studios)>1:
            continue
        studio = studios[0] if studios else ti.studio
        target_key = name_key(target['title'])
        candidates = {}
        for tag in tag_tokens(target['tag']):
            for rid,(reference,key) in by_studio_tag.get((studio,tag),{}).items():
                if rid!=target['id'] and key in target_key and (reference['base'] not in TARGET_BASES or target['id'] in aggregator_target_ids):
                    candidates[rid] = reference
        for reference in sorted(candidates.values(),key=lambda r:r['id']):
            ri = identity(reference)
            ev = pair_evidence(target,reference,ti,ri)
            ev.update(match_basis='title_text',target_title_codes=[],title_studios=studios,
                      title_studio=studio,reference_title_key=name_key(reference['title']),
                      target_title_key=target_key,title_reference_count=len(candidates))
            title_reference_policy(ev,target,list(candidates.values()),reference,target['id'] in aggregator_target_ids)
            matches.append(dict(target_id=target['id'],reference_id=reference['id'],decision='uncertain',
                                reason='具体系列/期数标题完整对应，来源及演员标签一致；保留原候选并复核新的标题匹配。',evidence=ev))
    return matches


def quote(identifier):
    return '"' + identifier.replace('"', '""') + '"'


def read_analysis_items(db):
    """Read legacy exports or items with primary status derived from references."""
    fields = ('id','base','name','category','subcategory','date','title','tag','isPrimary')
    columns = {r[1] for r in db.execute('PRAGMA table_info(items)')}
    if not set(fields[:-1]) <= columns:
        raise ValueError('Source items table is missing required fields')
    if 'isPrimary' in columns:
        primary = 'i."isPrimary"'
    elif db.execute("SELECT 1 FROM sqlite_master WHERE type='table' AND name='items_reference'").fetchone():
        column = association_column(db,'items_reference','item_id','itemId')
        primary = 'NOT EXISTS (SELECT 1 FROM items_reference r WHERE r.'+quote(column)+'=i.id)'
    else:
        primary = '1'
    select = ','.join('i.'+quote(field) for field in fields[:-1]) + ',' + primary
    return [dict(zip(fields,row)) for row in db.execute('SELECT '+select+' FROM items i ORDER BY i.id')]


def readonly(path):
    db = sqlite3.connect(path.resolve().as_uri() + '?mode=ro', uri=True, timeout=30)
    db.row_factory = sqlite3.Row
    db.execute('PRAGMA query_only=ON')
    return db


def fingerprint(path):
    """Hash logical storage files, including any committed WAL data."""
    digest = hashlib.sha256()
    for candidate in (path, Path(str(path)+'-wal')):
        if candidate.exists():
            with candidate.open('rb') as stream:
                while chunk := stream.read(1024*1024):
                    digest.update(chunk)
    return digest.hexdigest()


def clone_table(db, schema, table):
    ddl, replacements = re.subn(
        r'^CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?(?:"items"|`items`|\[items\]|items)(?=\s|\()',
        'CREATE TABLE ' + quote(table), schema, count=1, flags=re.I)
    if replacements != 1:
        raise ValueError('Cannot safely identify source items table in CREATE TABLE SQL')
    db.execute(ddl)


def copy_rows(source, output, table, ids, columns):
    fields = ','.join(map(quote, columns))
    insert = f'INSERT INTO {quote(table)} ({fields}) VALUES ({",".join("?" for _ in columns)})'
    ordered = sorted(ids)
    for start in range(0, len(ordered), 500):
        batch = ordered[start:start+500]
        query = f'SELECT {fields} FROM items WHERE id IN ({",".join("?" for _ in batch)})'
        source_rows = source.execute(query, batch).fetchall()
        if len(source_rows) != len(batch):
            raise ValueError('Source rows missing during export')
        output.executemany(insert, (tuple(r) for r in source_rows))
        for row in source_rows:
            copied = output.execute(f'SELECT {fields} FROM {quote(table)} WHERE id=?', (row['id'],)).fetchone()
            if tuple(row) != tuple(copied):
                raise ValueError(f'Export differs from original row {row["id"]}')


def unique_output(path):
    path = path.resolve()
    path.parent.mkdir(parents=True, exist_ok=True)
    if not path.exists():
        return path
    stamp = dt.datetime.now(dt.timezone(dt.timedelta(hours=8))).strftime('%Y%m%d_%H%M%S_%f')
    return path.with_name(path.stem + '_' + stamp + path.suffix)


def create_output_links(db):
    db.execute('''CREATE TABLE items_reference (
        item_id INTEGER NOT NULL,
        reference_id INTEGER NOT NULL,
        PRIMARY KEY (item_id, reference_id),
        FOREIGN KEY (item_id) REFERENCES items(id),
        FOREIGN KEY (reference_id) REFERENCES items(id)
    )''')
    db.execute('CREATE INDEX idx_items_reference_reference_id ON items_reference(reference_id)')
    db.execute('''CREATE VIEW review_items AS
        SELECT i.* FROM items i
        WHERE EXISTS (SELECT 1 FROM matches m WHERE m.target_id=i.id AND m.decision='uncertain')
          AND NOT EXISTS (SELECT 1 FROM matches m WHERE m.target_id=i.id AND m.decision='confirmed')
    ''')
    db.execute('''CREATE VIEW rejected_items AS
        SELECT i.* FROM items i
        WHERE EXISTS (SELECT 1 FROM matches m WHERE m.target_id=i.id)
          AND NOT EXISTS (SELECT 1 FROM matches m WHERE m.target_id=i.id AND m.decision!='rejected')
    ''')
    db.execute('''CREATE VIEW reference_items AS
        SELECT i.* FROM items i
        WHERE EXISTS (SELECT 1 FROM items_reference r WHERE r.reference_id=i.id)
    ''')


def refresh_references(db):
    # The link table mirrors the relationships retained in matches.
    policy = db.execute("SELECT value FROM run_metadata WHERE key='items_reference_policy'").fetchone()
    predicate = " WHERE decision='confirmed'" if policy and policy[0]=='confirmed-only' else ''
    db.execute('DELETE FROM items_reference')
    db.execute('INSERT INTO items_reference(item_id,reference_id) SELECT target_id,reference_id FROM matches'+predicate)


def summary(db):
    counts = {}
    for table in ('items', 'review_items', 'rejected_items'):
        counts[table] = dict(db.execute(f'SELECT base,count(*) FROM {quote(table)} GROUP BY base'))
    counts['confirmed_items'] = dict(db.execute('''SELECT i.base,count(*) FROM items i
        WHERE EXISTS (SELECT 1 FROM matches m WHERE m.target_id=i.id AND m.decision='confirmed')
        GROUP BY i.base'''))
    counts['items_reference'] = db.execute('SELECT count(*) FROM items_reference').fetchone()[0]
    counts['reference_items'] = db.execute('SELECT count(*) FROM reference_items').fetchone()[0]
    counts['match_decisions'] = dict(db.execute('SELECT decision,count(*) FROM matches GROUP BY decision'))
    return counts


def prune_confirmed_candidates(db):
    """Keep the primary match once confirmed, without choosing unresolved pairs."""
    if db.execute("SELECT 1 FROM matches WHERE decision='confirmed' GROUP BY target_id HAVING count(*)>1 LIMIT 1").fetchone():
        raise ValueError('A target has multiple confirmed references; resolve the primary item before pruning')
    predicate = "decision!='confirmed' AND target_id IN (SELECT target_id FROM matches WHERE decision='confirmed')"
    removed = dict(db.execute('SELECT decision,count(*) FROM matches WHERE '+predicate+' GROUP BY decision'))
    targets = db.execute('SELECT count(DISTINCT target_id) FROM matches WHERE '+predicate).fetchone()[0]
    db.execute('DELETE FROM matches WHERE '+predicate)
    db.execute("CREATE UNIQUE INDEX IF NOT EXISTS idx_matches_confirmed_target ON matches(target_id) WHERE decision='confirmed'")
    refresh_references(db)
    changes = dict(removed_matches=sum(removed.values()),affected_targets=targets,removed_decisions=removed)
    db.executemany('INSERT OR REPLACE INTO run_metadata VALUES (?,?)',(
        ('confirmed_candidate_policy','confirmed-only'),
        ('summary',json.dumps(summary(db),ensure_ascii=False)),
        ('semantic_review_pair_count',str(db.execute("SELECT count(*) FROM matches WHERE stage='semantic_review'").fetchone()[0])),
        ('title_review_pair_count',str(db.execute("SELECT count(*) FROM matches WHERE stage='title_code_review'").fetchone()[0])),
    ))
    if changes['removed_matches']:
        db.executemany('INSERT OR REPLACE INTO run_metadata VALUES (?,?)',(
            ('confirmed_candidate_prune_counts',json.dumps(changes)),
            ('confirmed_candidate_pruned_at',dt.datetime.now(dt.timezone(dt.timedelta(hours=8))).isoformat()),
        ))
    return changes


def prune_confirmed_output(output_path):
    output_path = output_path.resolve()
    with contextlib.closing(sqlite3.connect(output_path.as_uri()+'?mode=rw',uri=True,timeout=30)) as db, db:
        db.execute('PRAGMA foreign_keys=ON')
        validate_export_identity(db,output_path)
        validate_unified_output(db)
        metadata = dict(db.execute('SELECT key,value FROM run_metadata'))
        source_path = Path(metadata['source_path'])
        before = fingerprint(source_path)
        if before!=metadata['source_sha256']:
            raise ValueError('Source changed since the export; pruning requires the original snapshot')
        backup_path = backup_export(db,output_path,'before_confirmed_prune')
        db.execute('BEGIN IMMEDIATE')
        changes = prune_confirmed_candidates(db)
        validate_unified_output(db)
        if fingerprint(source_path)!=before:
            raise ValueError('Source changed while pruning confirmed candidates')
        db.execute('INSERT OR REPLACE INTO run_metadata VALUES (?,?)',('confirmed_candidate_prune_backup_path',str(backup_path)))
        report = summary(db)
    print(json.dumps({'output':str(output_path),'backup':str(backup_path),**changes,**report},ensure_ascii=False,indent=2))
    return changes


def sync_confirmed_output(output_path):
    """Rebuild links from manually reviewed matches without rewriting them."""
    output_path = output_path.resolve()
    with contextlib.closing(sqlite3.connect(output_path.as_uri()+'?mode=rw',uri=True,timeout=30)) as db, db:
        db.execute('PRAGMA foreign_keys=ON')
        validate_export_identity(db,output_path)
        validate_unified_output(db,check_relationships=False)
        backup_path = backup_export(db,output_path,'before_confirmed_sync')
        db.execute('BEGIN IMMEDIATE')
        old_links = db.execute('SELECT count(*) FROM items_reference').fetchone()[0]
        db.execute('INSERT OR REPLACE INTO run_metadata VALUES (?,?)',('items_reference_policy','confirmed-only'))
        refresh_references(db)
        validate_unified_output(db)
        report = summary(db)
        changes = dict(previous_links=old_links,confirmed_links=report['items_reference'])
        db.executemany('INSERT OR REPLACE INTO run_metadata VALUES (?,?)',(
            ('summary',json.dumps(report,ensure_ascii=False)),
            ('confirmed_links_sync_counts',json.dumps(changes)),
            ('confirmed_links_sync_backup_path',str(backup_path)),
            ('confirmed_links_synced_at',dt.datetime.now(dt.timezone(dt.timedelta(hours=8))).isoformat()),
        ))
    print(json.dumps({'output':str(output_path),'backup':str(backup_path),**changes,**report},ensure_ascii=False,indent=2))
    return changes


def apply_reviews(db, reviews, title_review=False):
    seen = set()
    for review in reviews:
        key = (review['target_id'], review['reference_id'])
        if key in seen:
            raise ValueError(f'Duplicate review for {key}')
        seen.add(key)
        if review['decision'] not in ('confirmed', 'uncertain', 'rejected') or not review.get('reason', '').strip():
            raise ValueError(f'Invalid decision or missing reason for {key}')
        old = db.execute('SELECT evidence FROM matches WHERE target_id=? AND reference_id=?', key).fetchone()
        if not old:
            if review['decision']!='confirmed' and db.execute("SELECT 1 FROM matches WHERE target_id=? AND decision='confirmed'",(key[0],)).fetchone() and db.execute('SELECT 1 FROM items WHERE id=?',(key[1],)).fetchone():
                continue
            raise ValueError(f'Review pair {key} is not in the export')
        evidence = json.loads(old[0])
        item_columns = [r[1] for r in db.execute('PRAGMA table_info(items)')]
        item_rows = [db.execute('SELECT * FROM items WHERE id=?', (item_id,)).fetchone() for item_id in key]
        ti, ri = [identity(dict(zip(item_columns, row))).__dict__ for row in item_rows]
        title_verified = False
        if title_review:
            basis = evidence.get('match_basis')
            if basis not in ('title_code','title_text'):
                raise ValueError(f'Review pair {key} is not a title-code candidate')
            if basis=='title_code':
                title_verified = (
                bool(ri['code']) and evidence.get('matched_title_code') == ri['code']
                and ri['code'] in evidence.get('target_title_codes', ())
                and evidence.get('title_studio') == ri['studio']
                and len(evidence.get('target_title_codes', ())) == 1
                and len(evidence.get('title_studios', ())) <= 1
                and (evidence.get('title_reference_count') == 1 or
                     evidence.get('preferred_reference_count')==1 and evidence.get('preferred_reference_id')==key[1])
                )
            else:
                reference_title_key = evidence.get('reference_title_key','')
                title_verified = (not ti['code'] and not evidence.get('target_title_codes')
                    and len(reference_title_key)>=8
                    and reference_title_key in evidence.get('target_title_key','')
                    and bool(evidence.get('common_tags'))
                    and evidence.get('title_studio')==ri['studio']
                    and (evidence.get('title_reference_count')==1 or
                         evidence.get('preferred_reference_count')==1 and evidence.get('preferred_reference_id')==key[1]))
            reference_base = db.execute('SELECT base FROM items WHERE id=?', (key[1],)).fetchone()
            aggregator_valid = (reference_base and reference_base[0] not in TARGET_BASES or
                                evidence.get('aggregator_reference_allowed') and evidence.get('primary_direction_valid'))
            if review['decision']=='confirmed' and (not title_verified or not reference_base or not aggregator_valid):
                raise ValueError(f'Cannot confirm ambiguous title-code candidate {key}')
        if review['decision'] == 'confirmed' and not title_verified and ti['code'] and ri['code'] and ti['code'] != ri['code']:
            raise ValueError(f'Cannot confirm conflicting complete codes for {key}')
        if review['decision'] == 'confirmed' and not title_verified and ti['explicit_studio'] and ri['explicit_studio'] and ti['explicit_studio'] != ri['explicit_studio']:
            raise ValueError(f'Cannot confirm conflicting explicit studios for {key}')
        db.execute('UPDATE matches SET decision=?, proposed_isPrimary=?, reason=?, stage=? WHERE target_id=? AND reference_id=?',
                   (review['decision'], 0 if review['decision']=='confirmed' else None,
                    review['reason'], 'title_code_review' if title_review else 'semantic_review', *key))
    refresh_references(db)
    db.execute('INSERT OR REPLACE INTO run_metadata(key,value) VALUES (?,?)', ('summary', json.dumps(summary(db), ensure_ascii=False)))
    db.executemany('INSERT OR REPLACE INTO run_metadata(key,value) VALUES (?,?)', (
        ('reviewed_at', dt.datetime.now(dt.timezone(dt.timedelta(hours=8))).isoformat()),
        ('semantic_review_pair_count', str(db.execute("SELECT count(*) FROM matches WHERE stage='semantic_review'").fetchone()[0])),
        ('title_review_pair_count', str(db.execute("SELECT count(*) FROM matches WHERE stage='title_code_review'").fetchone()[0])),
    ))


def add_title_matches(db, source, rows, protected_ids=(), rejected_reference_scope=None):
    protected = {r[0] for r in db.execute("SELECT DISTINCT target_id FROM matches WHERE decision='confirmed' OR stage='user_correction'")}
    metadata = dict(db.execute('SELECT key,value FROM run_metadata'))
    scope = rejected_reference_scope or metadata.get('rejected_title_reference_scope','external')
    if scope not in ('external','include-aggregators'):
        raise ValueError('Invalid rejected title reference scope')
    aggregator_ids = set()
    if scope=='include-aggregators':
        aggregator_ids.update(json.loads(metadata.get('title_aggregator_target_ids','[]')))
        aggregator_ids.update(r[0] for r in db.execute('SELECT id FROM rejected_items'))
    candidates = find_title_matches(rows, protected | set(protected_ids),aggregator_ids)
    columns = [r[1] for r in source.execute('PRAGMA table_info(items)')]
    if columns != [r[1] for r in db.execute('PRAGMA table_info(items)')]:
        raise ValueError('Source and export item columns differ')
    ids = {m[k] for m in candidates for k in ('target_id','reference_id')}
    existing_ids = {r[0] for r in db.execute('SELECT id FROM items')}
    copy_rows(source,db,'items',ids-existing_ids,columns)
    added, reconsidered = 0, 0
    for match in candidates:
        key = (match['target_id'],match['reference_id'])
        old = db.execute('SELECT decision,reason,evidence,stage FROM matches WHERE target_id=? AND reference_id=?',key).fetchone()
        if old and old[3] in ('title_code_candidate','title_code_review'):
            continue
        evidence = match['evidence']
        if old:
            evidence['previous_match'] = dict(decision=old[0],reason=old[1],evidence=json.loads(old[2]),stage=old[3])
            db.execute('''UPDATE matches SET decision='uncertain',proposed_isPrimary=NULL,
                reason=?,evidence=?,stage='title_code_candidate' WHERE target_id=? AND reference_id=?''',
                (match['reason'],json.dumps(evidence,ensure_ascii=False),*key))
            reconsidered += 1
        else:
            db.execute('INSERT INTO matches VALUES (?,?,?,?,?,?,?)',
                       (*key,'uncertain',None,match['reason'],json.dumps(evidence,ensure_ascii=False),'title_code_candidate'))
            added += 1
    refresh_references(db)
    db.executemany('INSERT OR REPLACE INTO run_metadata(key,value) VALUES (?,?)', (
        ('summary',json.dumps(summary(db),ensure_ascii=False)),
        ('title_candidate_pair_count',str(db.execute("SELECT count(*) FROM matches WHERE stage IN ('title_code_candidate','title_code_review')").fetchone()[0])),
        ('rejected_title_reference_scope',scope),
        ('title_aggregator_target_ids',json.dumps(sorted(aggregator_ids))),
    ))
    return dict(title_candidates=len(candidates),added_matches=added,reconsidered_matches=reconsidered,imported_items=len(ids-existing_ids))


def refine_title_output(output_path, title_reviews=None, rejected_reference_scope=None):
    output_path = output_path.resolve()
    with contextlib.closing(sqlite3.connect(output_path.as_uri()+'?mode=rw',uri=True,timeout=30)) as db, db:
        db.execute('PRAGMA foreign_keys=ON')
        validate_export_identity(db,output_path)
        validate_unified_output(db)
        metadata = dict(db.execute('SELECT key,value FROM run_metadata'))
        source_path = Path(metadata['source_path'])
        before = fingerprint(source_path)
        if before != metadata['source_sha256']:
            raise ValueError('Source changed since the export; cannot refresh title candidates from a different snapshot')
        backup_path = backup_export(db,output_path,'before_title_refine')
        db.execute('BEGIN IMMEDIATE')
        with contextlib.closing(readonly(source_path)) as source:
            source.execute('BEGIN')
            rows = read_analysis_items(source)
            changes = add_title_matches(db,source,rows,rejected_reference_scope=rejected_reference_scope)
            if title_reviews is not None:
                apply_reviews(db,title_reviews,title_review=True)
            prune_confirmed_candidates(db)
            validate_unified_output(db)
            if fingerprint(source_path) != before:
                raise ValueError('Source changed during title refinement')
        db.executemany('INSERT OR REPLACE INTO run_metadata(key,value) VALUES (?,?)', (
            ('title_refinement_backup_path',str(backup_path)),
            ('title_refined_at',dt.datetime.now(dt.timezone(dt.timedelta(hours=8))).isoformat()),
        ))
        report = summary(db)
    print(json.dumps({'output':str(output_path),'backup':str(backup_path),**changes,**report},ensure_ascii=False,indent=2))
    return changes


def scan(source_path, output_path, reviews=None, corrections=None, title_reviews=None, rejected_reference_scope=None, audit_report=None):
    source_path = source_path.resolve()
    if source_path == output_path.resolve():
        raise ValueError('Source and output must be different files')
    before = fingerprint(source_path)
    with contextlib.closing(readonly(source_path)) as source:
        source.execute('BEGIN')
        schema = source.execute("SELECT sql FROM sqlite_master WHERE type='table' AND name='items'").fetchone()
        if not schema:
            raise ValueError('Source does not have an items table')
        columns = [r['name'] for r in source.execute('PRAGMA table_info(items)')]
        rows = read_analysis_items(source)
        matches = find_matches(rows,include_title_fallback=False)
        related_ids = {m[key] for m in matches for key in ('target_id', 'reference_id')}
        output_path = unique_output(output_path)
        # Exclusive creation protects an existing result, even under a race.
        with output_path.open('xb'):
            pass
        with contextlib.closing(sqlite3.connect(output_path)) as output, output:
            output.execute('PRAGMA foreign_keys=ON')
            output.execute('BEGIN')
            clone_table(output, schema[0], 'items')
            output.execute('''
                CREATE TABLE matches (
                    target_id INTEGER NOT NULL, reference_id INTEGER NOT NULL,
                    decision TEXT NOT NULL CHECK(decision IN ('confirmed','uncertain','rejected')),
                    proposed_isPrimary BOOLEAN, reason TEXT NOT NULL, evidence TEXT NOT NULL,
                    stage TEXT NOT NULL, PRIMARY KEY(target_id,reference_id),
                    CHECK((decision='confirmed' AND proposed_isPrimary IS 0) OR
                          (decision!='confirmed' AND proposed_isPrimary IS NULL))
                )
            ''')
            output.execute('CREATE INDEX idx_matches_decision ON matches(decision,target_id)')
            output.execute('CREATE TABLE run_metadata(key TEXT PRIMARY KEY, value TEXT NOT NULL)')
            create_output_links(output)
            copy_rows(source, output, 'items', related_ids, columns)
            output.executemany('INSERT INTO matches VALUES (?,?,?,?,?,?,?)',
                ((m['target_id'], m['reference_id'], m['decision'], 0 if m['decision']=='confirmed' else None,
                  m['reason'], json.dumps(m['evidence'], ensure_ascii=False), 'rule') for m in matches))
            refresh_references(output)
            metadata = {
                'source_path': str(source_path), 'source_sha256': before,
                'created_at': dt.datetime.now(dt.timezone(dt.timedelta(hours=8))).isoformat(),
                'source_row_count': str(len(rows)), 'target_bases': json.dumps(sorted(TARGET_BASES)),
                'source_primary_counts': json.dumps(dict(collections.Counter(str(r['isPrimary']) for r in rows))),
                'matching_method': 'studio-scoped complete codes + local lexical candidate retrieval + explicit semantic review',
                'source_unchanged': 'true',
                'output_schema_version': '3',
                'date_code_separator_policy': 'literal-date-separators-v1',
                'summary': json.dumps(summary(output), ensure_ascii=False),
            }
            output.executemany('INSERT INTO run_metadata VALUES (?,?)', metadata.items())
            if reviews is not None:
                apply_reviews(output, reviews)
            add_title_matches(output,source,rows,{c['target_id'] for c in corrections or ()},rejected_reference_scope)
            if title_reviews is not None:
                apply_reviews(output,title_reviews,title_review=True)
            if corrections is not None:
                apply_corrections(output, source, corrections)
            if audit_report is not None:
                apply_title_audit(output,source,audit_report)
            prune_confirmed_candidates(output)
            if fingerprint(source_path) != before:
                raise RuntimeError('Source changed during analysis; export transaction will be rolled back')
            validate_unified_output(output)
            report = summary(output)
        source.rollback()
    print(json.dumps({'output': str(output_path), **report}, ensure_ascii=False, indent=2))
    return output_path


def validate_export_identity(db, output_path):
    objects = dict(db.execute("SELECT name,type FROM sqlite_master WHERE name NOT LIKE 'sqlite_%'"))
    if any(objects.get(name) != 'table' for name in ('items', 'matches', 'run_metadata')):
        raise ValueError('Not an isPrimary analysis export')
    source = db.execute("SELECT value FROM run_metadata WHERE key='source_path'").fetchone()
    if not source:
        raise ValueError('Export is missing its source identity')
    source_path = Path(source[0]).resolve()
    if source_path == output_path.resolve() or (source_path.exists() and source_path.samefile(output_path)):
        raise ValueError('Output/source identity is invalid')
    return objects


def validate_unified_output(db,check_relationships=True):
    objects = dict(db.execute("SELECT name,type FROM sqlite_master WHERE name NOT LIKE 'sqlite_%'"))
    if objects.get('items_reference') != 'table' or any(
        objects.get(name) != 'view' for name in ('review_items', 'rejected_items', 'reference_items')
    ):
        raise ValueError('Export requires upgrade to the unified items layout')
    columns = [(r[1], r[2].upper(), r[3], r[5]) for r in db.execute('PRAGMA table_info(items_reference)')]
    if columns != [('item_id', 'INTEGER', 1, 1), ('reference_id', 'INTEGER', 1, 2)]:
        raise ValueError('Unexpected items_reference schema')
    foreign_keys = {(r[2], r[3], r[4]) for r in db.execute('PRAGMA foreign_key_list(items_reference)')}
    if foreign_keys != {('items', 'item_id', 'id'), ('items', 'reference_id', 'id')}:
        raise ValueError('items_reference must link both endpoints to items.id')
    if not check_relationships:
        return
    if db.execute('PRAGMA foreign_key_check').fetchone():
        raise ValueError('Candidate relationship points to a missing item')
    link_policy = db.execute("SELECT value FROM run_metadata WHERE key='items_reference_policy'").fetchone()
    predicate = " WHERE decision='confirmed'" if link_policy and link_policy[0]=='confirmed-only' else ''
    for left, right in (
        ('SELECT target_id,reference_id FROM matches'+predicate, 'SELECT item_id,reference_id FROM items_reference'),
        ('SELECT item_id,reference_id FROM items_reference', 'SELECT target_id,reference_id FROM matches'+predicate),
    ):
        if db.execute(f'SELECT 1 FROM ({left} EXCEPT {right}) LIMIT 1').fetchone():
            raise ValueError('items_reference differs from the complete candidate relationships')
    policy = db.execute("SELECT value FROM run_metadata WHERE key='confirmed_candidate_policy'").fetchone()
    if policy and policy[0]=='confirmed-only' and db.execute("SELECT 1 FROM matches WHERE decision!='confirmed' AND target_id IN (SELECT target_id FROM matches WHERE decision='confirmed') LIMIT 1").fetchone():
        raise ValueError('Confirmed target retains an uncertain or rejected candidate')
    if policy and policy[0]=='confirmed-only' and db.execute("SELECT 1 FROM matches WHERE decision='confirmed' GROUP BY target_id HAVING count(*)>1 LIMIT 1").fetchone():
        raise ValueError('A target has multiple confirmed references')


def backup_export(db, output_path, label='backup'):
    stamp = dt.datetime.now(dt.timezone(dt.timedelta(hours=8))).strftime('%Y%m%d_%H%M%S_%f')
    backup_path = unique_output(output_path.with_name(output_path.stem+'_'+label+'_'+stamp+output_path.suffix))
    with backup_path.open('xb'):
        pass
    with contextlib.closing(sqlite3.connect(backup_path)) as backup:
        db.backup(backup)
    return backup_path


def apply_title_audit(db, source, audit):
    """Write the reviewed full-title inventory without changing primary choices."""
    metadata = dict(db.execute('SELECT key,value FROM run_metadata'))
    if Path(audit['source']).resolve()!=Path(metadata['source_path']).resolve():
        raise ValueError('Title audit belongs to a different source database')
    csv_path = Path(audit['csv'])
    with csv_path.open(encoding='utf-8-sig',newline='') as stream:
        records = list(csv.DictReader(stream))
    if len(records)!=audit['title_candidate_pairs']:
        raise ValueError('Title audit candidate count differs from the CSV')
    match_fields = ('target_id','reference_id','decision','proposed_isPrimary','reason','evidence','stage')
    matches = {(r[0],r[1]):dict(zip(match_fields,r)) for r in db.execute('SELECT '+','.join(match_fields)+' FROM matches')}
    item_fields = ('id','base','name','category','subcategory','date','title','tag')
    items = {r[0]:dict(zip(item_fields,r)) for r in db.execute('SELECT '+','.join(item_fields)+' FROM items')}
    reviewed = {(r['target_id'],r['reference_id']):r for r in audit['reviewed_direct_candidates']}
    annotations, additions = {}, {}
    for record in records:
        key = (int(record['target_id']),int(record['reference_id']))
        if key in annotations:
            raise ValueError(f'Duplicate title audit pair {key}')
        for item_id in key:
            if item_id not in items:
                row = source.execute('SELECT '+','.join(item_fields)+' FROM items WHERE id=?',(item_id,)).fetchone()
                if not row:
                    raise ValueError(f'Title audit refers to missing original item {item_id}')
                items[item_id] = dict(zip(item_fields,row))
        target, reference = (items[i] for i in key)
        if (target['title'] or '')!=record['target_title'] or (reference['title'] or '')!=record['reference_title'] or (reference['name'] or '')!=record['reference_name']:
            raise ValueError(f'Title audit item data changed for {key}')
        existing = matches.get(key)
        current = record['current_decision']
        if not existing and current in ('uncertain','rejected') and any(m['target_id']==key[0] and m['decision']=='confirmed' for m in matches.values()):
            continue
        details = dict(audit_date=audit['audit_date'],match_basis=record['match_basis'],
                       title_number=record['title_number'],audit_status=record['audit_status'],
                       reference_name=record['reference_name'])
        if current=='not_recorded':
            review = reviewed.get(key)
            if not review or review['status'] not in ('rejected_after_review','covered_by_confirmed_chain'):
                raise ValueError(f'Missing reviewed decision for new title pair {key}')
            decision = 'rejected' if review['status']=='rejected_after_review' else 'uncertain'
            if existing and (existing['stage']!='title_audit' or existing['decision']!=decision):
                raise ValueError(f'New title audit pair {key} conflicts with an existing decision')
            if decision=='uncertain':
                chain = [key[0]]
                while chain[-1]!=key[1]:
                    parents = [m['reference_id'] for m in matches.values() if m['target_id']==chain[-1] and m['decision']=='confirmed']
                    if len(parents)!=1 or parents[0] in chain:
                        raise ValueError(f'Title audit pair {key} is not covered by a confirmed chain')
                    chain.append(parents[0])
                details['confirmed_chain'] = chain
            details['review_reason'] = review['reason']
            if not existing and any(m['target_id']==key[0] and m['decision']=='confirmed' for m in matches.values()):
                continue
            if not existing:
                evidence = pair_evidence(target,reference,identity(target),identity(reference))
                evidence['title_audit'] = details
                reason = ('全量标题复查：编号同号，但作品内容及演员不同，保留原confirmed主项。' if decision=='rejected' else
                          '全量标题复查：已有confirmed引用链覆盖此参考项，保留用户指定的直接主项，本条仅作为备选关联。')
                additions[key] = (*key,decision,None,reason,json.dumps(evidence,ensure_ascii=False),'title_audit')
        elif not existing or existing['decision']!=current:
            raise ValueError(f'Title audit decision changed for {key}')
        annotations[key] = details
    for record in audit['other_confirmed_records']:
        key = (record['target_id'],record['reference_id'])
        if key not in matches or matches[key]['decision']!='confirmed':
            raise ValueError(f'Preserved confirmed title audit pair {key} changed')
        annotations[key] = dict(audit_date=audit['audit_date'],audit_status='preserved_confirmation',
                                match_basis=matches[key]['stage'],title_numbers=record['title_numbers'])
    updated = 0
    for key, existing in matches.items():
        details = annotations.get(key,dict(audit_date=audit['audit_date'],audit_status='not_in_title_lookup',
                                          match_basis='preserved_candidate',title_numbers=title_codes(items[key[0]])))
        evidence = json.loads(existing['evidence'])
        if evidence.get('title_audit')!=details:
            evidence['title_audit'] = details
            db.execute('UPDATE matches SET evidence=? WHERE target_id=? AND reference_id=?',
                       (json.dumps(evidence,ensure_ascii=False),*key))
            updated += 1
    existing_ids = {r[0] for r in db.execute('SELECT id FROM items')}
    required_ids = {i for key in additions for i in key}
    copy_rows(source,db,'items',required_ids-existing_ids,[r[1] for r in source.execute('PRAGMA table_info(items)')])
    db.executemany('INSERT INTO matches VALUES (?,?,?,?,?,?,?)',additions.values())
    refresh_references(db)
    result = dict(audit_candidates=len(records),added_matches=len(additions),updated_evidence=updated,
                  total_audited_matches=db.execute('SELECT count(*) FROM matches').fetchone()[0])
    db.executemany('INSERT OR REPLACE INTO run_metadata(key,value) VALUES (?,?)', (
        ('summary',json.dumps(summary(db),ensure_ascii=False)),('title_audit_date',audit['audit_date']),
        ('title_audit_csv_path',str(csv_path.resolve())),('title_audit_report_path',audit.get('report_path','')),
        ('title_audit_counts',json.dumps(result)),('title_audit_primary_choices_preserved','true'),
    ))
    if updated or additions:
        db.execute('INSERT OR REPLACE INTO run_metadata VALUES (?,?)',
                   ('title_audit_applied_at',dt.datetime.now(dt.timezone(dt.timedelta(hours=8))).isoformat()))
    return result


def apply_title_audit_output(output_path, audit):
    output_path = output_path.resolve()
    with contextlib.closing(sqlite3.connect(output_path.as_uri()+'?mode=rw',uri=True,timeout=30)) as db, db:
        db.execute('PRAGMA foreign_keys=ON')
        validate_export_identity(db,output_path)
        validate_unified_output(db)
        metadata = dict(db.execute('SELECT key,value FROM run_metadata'))
        source_path = Path(metadata['source_path']);before=fingerprint(source_path)
        if before!=metadata['source_sha256']:
            raise ValueError('Source changed since the export; title audit cannot use a different snapshot')
        backup_path = backup_export(db,output_path,'before_title_audit')
        db.execute('BEGIN IMMEDIATE')
        with contextlib.closing(readonly(source_path)) as source:
            source.execute('BEGIN')
            changes = apply_title_audit(db,source,audit)
            prune_confirmed_candidates(db)
            validate_unified_output(db)
            if fingerprint(source_path)!=before:
                raise ValueError('Source changed while applying title audit')
        db.execute('INSERT OR REPLACE INTO run_metadata VALUES (?,?)',('title_audit_backup_path',str(backup_path)))
        report = summary(db)
    print(json.dumps({'output':str(output_path),'backup':str(backup_path),**changes,**report},ensure_ascii=False,indent=2))
    return changes


def separator_evidence(target, reference):
    """Require literal date-code equality in the name or title independently."""
    ti, ri = identity(target), identity(reference)
    title_numbers = title_codes(target)
    target_match = DATE_CODE_RE.search(text(target['name'] or target['subcategory']))
    reference_match = DATE_CODE_RE.search(text(reference['name'] or reference['subcategory']))
    title_matches = list(DATE_CODE_RE.finditer(text(target['title'])))
    def conflicts(match):
        return bool(match and reference_match and match.groups()==reference_match.groups()
                    and match.group(0)!=reference_match.group(0))
    return dict(policy='literal-date-separators-v1',
                name_code_equal=bool(ti.code) and ti.code==ri.code,
                title_code_equal=bool(ri.code) and ri.code in title_numbers,
                name_separator_conflict=conflicts(target_match),
                title_separator_conflict=any(conflicts(match) for match in title_matches))


def refine_separator_matches(db):
    items = {row['id']:row for row in read_analysis_items(db)}
    fields = ('target_id','reference_id','decision','proposed_isPrimary','reason','evidence','stage')
    rows = [dict(zip(fields,row)) for row in db.execute('SELECT '+','.join(fields)+' FROM matches')]
    counts = collections.Counter(updated_evidence=0,rejected_matches=0,retained_title_confirmations=0)
    for match in rows:
        target, reference = items[match['target_id']], items[match['reference_id']]
        ti, ri = identity(target), identity(reference)
        old_evidence = json.loads(match['evidence'])
        evidence = dict(old_evidence)
        evidence.update(pair_evidence(target,reference,ti,ri))
        if 'target_title_codes' in evidence:
            evidence['target_title_codes'] = title_codes(target)
        if 'matched_title_code' in evidence:
            evidence['matched_title_code'] = ri.code
        if 'name_title_code_disagreement' in evidence:
            evidence['name_title_code_disagreement'] = bool(ti.code) and ti.code!=ri.code
        details = separator_evidence(target,reference)
        supported = details['name_code_equal'] or details['title_code_equal']
        conflict = details['name_separator_conflict'] or details['title_separator_conflict']
        decision, proposal, reason, stage = (match[k] for k in ('decision','proposed_isPrimary','reason','stage'))
        if conflict and not supported and match['decision']!='rejected':
            if match['stage']=='user_correction':
                raise ValueError(f"Authoritative correction {(match['target_id'],match['reference_id'])} conflicts with literal separators")
            decision, proposal, stage = 'rejected', None, 'separator_review'
            reason = '日期式作品编号的下划线、连字符或空格不同；名称及标题均无完全一致编号，不能按同号匹配。'
            counts['rejected_matches'] += 1
        if match['decision']=='confirmed' and not details['name_code_equal'] and details['title_code_equal']:
            counts['retained_title_confirmations'] += 1
            details['match_basis'] = 'literal_title_code'
        else:
            details['match_basis'] = 'literal_name_code' if details['name_code_equal'] else 'preserved_other_evidence'
        previous = old_evidence.get('separator_review')
        if previous:
            details['previous_match'] = previous['previous_match']
        else:
            details['previous_match'] = {k:match[k] for k in ('decision','proposed_isPrimary','reason','stage')}
            details['previous_match']['evidence'] = old_evidence
        evidence['separator_review'] = details
        if evidence!=old_evidence or decision!=match['decision']:
            db.execute('UPDATE matches SET decision=?,proposed_isPrimary=?,reason=?,evidence=?,stage=? WHERE target_id=? AND reference_id=?',
                       (decision,proposal,reason,json.dumps(evidence,ensure_ascii=False),stage,match['target_id'],match['reference_id']))
            counts['updated_evidence'] += 1
    refresh_references(db)
    db.executemany('INSERT OR REPLACE INTO run_metadata VALUES (?,?)',(
        ('date_code_separator_policy','literal-date-separators-v1'),
        ('summary',json.dumps(summary(db),ensure_ascii=False)),
    ))
    if counts['updated_evidence']:
        db.executemany('INSERT OR REPLACE INTO run_metadata VALUES (?,?)',(
            ('separator_review_counts',json.dumps(dict(counts))),
            ('separator_review_applied_at',dt.datetime.now(dt.timezone(dt.timedelta(hours=8))).isoformat()),
        ))
    return dict(counts)


def refine_separator_output(output_path):
    output_path = output_path.resolve()
    with contextlib.closing(sqlite3.connect(output_path.as_uri()+'?mode=rw',uri=True,timeout=30)) as db, db:
        db.execute('PRAGMA foreign_keys=ON')
        validate_export_identity(db,output_path)
        validate_unified_output(db)
        metadata = dict(db.execute('SELECT key,value FROM run_metadata'))
        source_path = Path(metadata['source_path'])
        before = fingerprint(source_path)
        if before!=metadata['source_sha256']:
            raise ValueError('Source changed since the export; separator review requires the original snapshot')
        backup_path = backup_export(db,output_path,'before_separator_review')
        db.execute('BEGIN IMMEDIATE')
        changes = refine_separator_matches(db)
        prune_confirmed_candidates(db)
        validate_unified_output(db)
        if fingerprint(source_path)!=before:
            raise ValueError('Source changed while reviewing separators')
        db.execute('INSERT OR REPLACE INTO run_metadata VALUES (?,?)',('separator_review_backup_path',str(backup_path)))
        report = summary(db)
    print(json.dumps({'output':str(output_path),'backup':str(backup_path),**changes,**report},ensure_ascii=False,indent=2))
    return changes


def apply_corrections(db, source, corrections):
    """Apply authoritative user-provided pairs, retaining the previous evidence.

    Unlike semantic reviews, explicit corrections may change the reference ID,
    override incomplete/mistaken codes, and reference another aggregator base.
    The previous key identifies the exact candidate to replace.
    """
    seen = set()
    columns = [r[1] for r in source.execute('PRAGMA table_info(items)')]
    if columns != [r[1] for r in db.execute('PRAGMA table_info(items)')]:
        raise ValueError('Source and export item columns differ')
    changed = 0
    for correction in corrections:
        tid = correction['target_id']
        rid = correction['reference_id']
        previous_rid = correction['previous_reference_id']
        if tid in seen or correction.get('decision') != 'confirmed' or not correction.get('reason', '').strip():
            raise ValueError(f'Duplicate target or invalid correction for {tid}')
        seen.add(tid)
        old = db.execute('SELECT reference_id,decision,reason,evidence,stage FROM matches WHERE target_id=? AND reference_id=?',
                         (tid, previous_rid)).fetchone()
        existing = db.execute('SELECT decision,stage FROM matches WHERE target_id=? AND reference_id=?', (tid, rid)).fetchone()
        if existing and tuple(existing) == ('confirmed', 'user_correction'):
            if previous_rid != rid and old:
                raise ValueError(f'Both old and corrected keys exist for {tid}')
            continue
        if not old:
            raise ValueError(f'Previous match ({tid},{previous_rid}) does not exist')
        if rid != previous_rid and existing:
            raise ValueError(f'Corrected match ({tid},{rid}) already exists')
        target = source.execute('SELECT * FROM items WHERE id=?', (tid,)).fetchone()
        reference = source.execute('SELECT * FROM items WHERE id=?', (rid,)).fetchone()
        if target is None or reference is None:
            raise ValueError(f'Correction ({tid},{rid}) refers to a missing source item')
        target, reference = dict(target), dict(reference)
        missing_ids = {item_id for item_id in (tid, rid)
                       if not db.execute('SELECT 1 FROM items WHERE id=?', (item_id,)).fetchone()}
        copy_rows(source, db, 'items', missing_ids, columns)
        evidence = pair_evidence(target, reference, identity(target), identity(reference))
        evidence['user_correction'] = {
            'authoritative': True,
            'previous_match': dict(reference_id=old[0], decision=old[1], reason=old[2],
                                   evidence=json.loads(old[3]), stage=old[4]),
        }
        db.execute('''UPDATE matches SET reference_id=?,decision='confirmed',proposed_isPrimary=0,
                      reason=?,evidence=?,stage='user_correction' WHERE target_id=? AND reference_id=?''',
                   (rid, correction['reason'], json.dumps(evidence, ensure_ascii=False), tid, previous_rid))
        changed += 1
    refresh_references(db)
    db.executemany('INSERT OR REPLACE INTO run_metadata(key,value) VALUES (?,?)', (
        ('summary', json.dumps(summary(db), ensure_ascii=False)),
        ('user_correction_count', str(db.execute("SELECT count(*) FROM matches WHERE stage='user_correction'").fetchone()[0])),
        ('semantic_review_pair_count', str(db.execute("SELECT count(*) FROM matches WHERE stage='semantic_review'").fetchone()[0])),
    ))
    if changed:
        db.execute('INSERT OR REPLACE INTO run_metadata(key,value) VALUES (?,?)',
                   ('corrected_at', dt.datetime.now(dt.timezone(dt.timedelta(hours=8))).isoformat()))
    return changed


def correct_output(output_path, corrections):
    output_path = output_path.resolve()
    with contextlib.closing(sqlite3.connect(output_path.as_uri()+'?mode=rw', uri=True, timeout=30)) as db, db:
        db.execute('PRAGMA foreign_keys=ON')
        validate_export_identity(db, output_path)
        validate_unified_output(db)
        metadata = dict(db.execute('SELECT key,value FROM run_metadata'))
        source_path = Path(metadata['source_path'])
        before = fingerprint(source_path)
        if before != metadata['source_sha256']:
            raise ValueError('Source changed since the export; cannot import original rows from a different snapshot')
        backup_path = backup_export(db, output_path, 'before_corrections')
        db.execute('BEGIN IMMEDIATE')
        with contextlib.closing(readonly(source_path)) as source:
            source.execute('BEGIN')
            changed = apply_corrections(db, source, corrections)
            prune_confirmed_candidates(db)
            validate_unified_output(db)
            if fingerprint(source_path) != before:
                raise ValueError('Source changed while applying corrections')
        db.execute('INSERT OR REPLACE INTO run_metadata(key,value) VALUES (?,?)', ('correction_backup_path', str(backup_path)))
        report = summary(db)
    print(json.dumps({'output': str(output_path), 'backup': str(backup_path), 'corrected_matches': changed,
                      **report}, ensure_ascii=False, indent=2))
    return changed


def upgrade_output(output_path):
    output_path = output_path.resolve()
    backup_path = None
    with contextlib.closing(sqlite3.connect(output_path.as_uri()+'?mode=rw', uri=True, timeout=30)) as db, db:
        db.execute('PRAGMA foreign_keys=ON')
        objects = validate_export_identity(db, output_path)
        legacy = ('review_items', 'rejected_items', 'reference_items')
        if objects.get('items_reference') == 'table':
            if has_legacy_columns(db):
                backup_path = backup_export(db,output_path,'before_association_columns')
                db.execute('BEGIN IMMEDIATE')
                normalize_association_columns(db)
                db.execute('INSERT OR REPLACE INTO run_metadata VALUES (?,?)',('output_schema_version','3'))
            validate_unified_output(db)
            if dict(db.execute('SELECT key,value FROM run_metadata')).get('confirmed_candidate_policy')!='confirmed-only':
                if backup_path is None:
                    backup_path = backup_export(db,output_path,'before_confirmed_prune')
                    db.execute('BEGIN IMMEDIATE')
                prune_confirmed_candidates(db)
                validate_unified_output(db)
            report = summary(db)
        else:
            if any(objects.get(name) != 'table' for name in legacy):
                raise ValueError('Legacy export is missing original item tables')
            backup_path = backup_export(db, output_path)
            # All DDL is executed individually: executescript would commit early
            # and leave a partially upgraded result after a validation failure.
            db.execute('BEGIN IMMEDIATE')
            original_columns = list(db.execute('PRAGMA table_info(items)'))
            fields = ','.join(quote(r[1]) for r in original_columns)
            for table in legacy:
                if list(db.execute(f'PRAGMA table_info({quote(table)})')) != original_columns:
                    raise ValueError(f'{table} schema differs from items')
                differences = ' OR '.join(f'd.{quote(r[1])} IS NOT s.{quote(r[1])}' for r in original_columns)
                if db.execute(f'SELECT 1 FROM items d JOIN {quote(table)} s ON d.id=s.id WHERE {differences} LIMIT 1').fetchone():
                    raise ValueError(f'Conflicting original row values in {table}')
                db.execute(f'''INSERT INTO items ({fields}) SELECT {fields} FROM {quote(table)} s
                    WHERE NOT EXISTS (SELECT 1 FROM items d WHERE d.id=s.id)''')
            for table in legacy:
                db.execute(f'DROP TABLE {quote(table)}')
            create_output_links(db)
            prune_confirmed_candidates(db)
            validate_unified_output(db)
            report = summary(db)
            db.executemany('INSERT OR REPLACE INTO run_metadata(key,value) VALUES (?,?)', (
                ('output_schema_version', '3'),
                ('upgraded_at', dt.datetime.now(dt.timezone(dt.timedelta(hours=8))).isoformat()),
                ('upgrade_backup_path', str(backup_path)),
                ('summary', json.dumps(report, ensure_ascii=False)),
            ))
    print(json.dumps({'output': str(output_path), 'backup': str(backup_path) if backup_path else None,
                      'upgraded': backup_path is not None, **report}, ensure_ascii=False, indent=2))
    return backup_path


def review_output(output_path, reviews):
    with contextlib.closing(sqlite3.connect(output_path.resolve().as_uri()+'?mode=rw', uri=True, timeout=30)) as db, db:
        db.execute('PRAGMA foreign_keys=ON')
        validate_export_identity(db, output_path)
        validate_unified_output(db)
        apply_reviews(db, reviews)
        prune_confirmed_candidates(db)
        validate_unified_output(db)
        report = summary(db)
    print(json.dumps({'output': str(output_path.resolve()), **report}, ensure_ascii=False, indent=2))


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument('command', choices=('scan', 'review', 'upgrade', 'correct', 'refine-title','apply-audit','refine-separators','prune-confirmed','sync-confirmed'))
    parser.add_argument('--source', type=Path, default=DATA_DIR/'mydb.db')
    parser.add_argument('--output', type=Path, default=DATA_DIR/'result.db')
    parser.add_argument('--reviews', type=Path, help='Explicit semantic review decisions as JSON')
    parser.add_argument('--corrections', type=Path, help='Authoritative user-provided reference corrections as JSON')
    parser.add_argument('--title-reviews', type=Path, help='Reviewed title-code candidates as JSON')
    parser.add_argument('--rejected-references',choices=('external','include-aggregators'),
                        help='Allow javfree/avsox references only for rejected targets')
    parser.add_argument('--audit-report',type=Path,help='Full title audit JSON report with its CSV inventory')
    args = parser.parse_args()
    if args.command == 'upgrade' and args.reviews:
        parser.error('upgrade preserves existing decisions and does not use --reviews')
    if args.command in ('upgrade', 'review') and args.corrections:
        parser.error('--corrections is used with scan or correct')
    if args.command == 'correct' and (not args.corrections or args.reviews):
        parser.error('correct requires --corrections and does not use --reviews')
    if args.title_reviews and args.command not in ('scan','refine-title'):
        parser.error('--title-reviews is used with scan or refine-title')
    if args.command=='refine-title' and (args.reviews or args.corrections):
        parser.error('refine-title uses --title-reviews, not --reviews or --corrections')
    if args.rejected_references and args.command not in ('scan','refine-title'):
        parser.error('--rejected-references is used with scan or refine-title')
    if args.audit_report and args.command not in ('scan','apply-audit'):
        parser.error('--audit-report is used with scan or apply-audit')
    if args.command=='apply-audit' and (not args.audit_report or args.reviews or args.corrections or args.title_reviews):
        parser.error('apply-audit requires --audit-report and does not use review/correction arguments')
    if args.command=='refine-separators' and (args.reviews or args.corrections):
        parser.error('refine-separators preserves existing review history and does not use review/correction arguments')
    if args.command=='prune-confirmed' and (args.reviews or args.corrections):
        parser.error('prune-confirmed preserves existing primary choices and does not use review/correction arguments')
    if args.command=='sync-confirmed' and (args.reviews or args.corrections):
        parser.error('sync-confirmed uses the current matches and does not use review/correction arguments')
    reviews = json.loads(args.reviews.read_text(encoding='utf-8-sig')) if args.reviews else None
    if reviews is not None and not isinstance(reviews, list):
        parser.error('--reviews must contain a JSON list')
    corrections = json.loads(args.corrections.read_text(encoding='utf-8-sig')) if args.corrections else None
    if corrections is not None and not isinstance(corrections, list):
        parser.error('--corrections must contain a JSON list')
    title_reviews = json.loads(args.title_reviews.read_text(encoding='utf-8-sig')) if args.title_reviews else None
    if title_reviews is not None and not isinstance(title_reviews,list):
        parser.error('--title-reviews must contain a JSON list')
    audit_report = json.loads(args.audit_report.read_text(encoding='utf-8-sig')) if args.audit_report else None
    if audit_report is not None:
        if not isinstance(audit_report,dict):
            parser.error('--audit-report must contain a JSON object')
        audit_report['report_path'] = str(args.audit_report.resolve())
    if args.command == 'scan':
        scan(args.source, args.output, reviews, corrections,title_reviews,args.rejected_references,audit_report)
    elif args.command == 'refine-separators':
        refine_separator_output(args.output)
    elif args.command == 'prune-confirmed':
        prune_confirmed_output(args.output)
    elif args.command == 'sync-confirmed':
        sync_confirmed_output(args.output)
    elif args.command == 'upgrade':
        upgrade_output(args.output)
    elif args.command == 'correct':
        correct_output(args.output, corrections)
    elif args.command == 'refine-title':
        refine_title_output(args.output,title_reviews,args.rejected_references)
    elif args.command == 'apply-audit':
        apply_title_audit_output(args.output,audit_report)
    else:
        if reviews is None:
            parser.error('review requires --reviews')
        review_output(args.output, reviews)


if __name__ == '__main__':
    main()
