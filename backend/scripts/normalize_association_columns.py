"""Normalize association columns and remove obsolete match flags, preserving retained data."""

import argparse
import contextlib
import datetime as dt
import hashlib
import json
import pickle
import sqlite3
from pathlib import Path

RENAMES = (
    ('items_match', 'itemId', 'item_id'),
    ('items_reference', 'itemId', 'item_id'),
    ('items_reference', 'referenceId', 'reference_id'),
)

MATCH_FLAG_COLUMNS = ('is_primary', 'isPrimary')


def quote(name):
    return '"'+name.replace('"','""')+'"'


def association_column(db, table, current, legacy):
    columns = {r[1] for r in db.execute('PRAGMA table_info('+quote(table)+')')}
    if current in columns and legacy in columns:
        raise ValueError(f'{table} contains both {legacy} and {current}')
    return current if current in columns else legacy


def has_legacy_columns(db):
    return any(old in {r[1] for r in db.execute('PRAGMA table_info('+quote(table)+')')}
               for table,old,new in RENAMES) or any(
        column in {r[1] for r in db.execute('PRAGMA table_info(items_match)')}
        for column in MATCH_FLAG_COLUMNS)


def normalize_association_columns(db):
    pending = []
    for table,old,new in RENAMES:
        columns = {r[1] for r in db.execute('PRAGMA table_info('+quote(table)+')')}
        if old in columns and new in columns:
            raise ValueError(f'{table} contains both {old} and {new}; cannot safely rename')
        if old in columns:
            pending.append((table,old,new))
    for table,old,new in pending:
        db.execute(f'ALTER TABLE {quote(table)} RENAME COLUMN {quote(old)} TO {quote(new)}')
    match_columns = {r[1] for r in db.execute('PRAGMA table_info(items_match)')}
    for column in MATCH_FLAG_COLUMNS:
        if column in match_columns:
            db.execute(f'ALTER TABLE items_match DROP COLUMN {quote(column)}')
            pending.append(('items_match', column, None))
    for table,column,old_names,index in (
        ('items_match','item_id',('idx_folder_match_itemId','idx_folder_match_item_id'),'idx_items_match_item_id'),
        ('items_reference','reference_id',('idx_items_reference_referenceId',),'idx_items_reference_reference_id'),
    ):
        if not db.execute("SELECT 1 FROM sqlite_master WHERE type='table' AND name=?",(table,)).fetchone():
            continue
        for old in old_names:
            owner = db.execute("SELECT tbl_name FROM sqlite_master WHERE type='index' AND name=?",(old,)).fetchone()
            if owner and owner[0]!=table:
                raise ValueError(f'Index {old} belongs to another table')
            db.execute('DROP INDEX IF EXISTS '+quote(old))
        existing = next((r for r in db.execute('PRAGMA index_list('+quote(table)+')') if r[1]==index),None)
        if existing and (existing[2] or [r[2] for r in db.execute('PRAGMA index_info('+quote(index)+')')]!=[column]):
            raise ValueError(f'Unexpected index definition: {index}')
        db.execute(f'CREATE INDEX IF NOT EXISTS {quote(index)} ON {quote(table)}({quote(column)})')
    return pending


def table_digest(db, table, excluded=()):
    columns = [r for r in db.execute('PRAGMA table_info('+quote(table)+')') if r[1] not in excluded]
    keys = [r[1] for r in sorted(columns,key=lambda r:r[5]) if r[5]]
    order = ','.join(map(quote,keys)) if keys else 'rowid'
    digest = hashlib.sha256();count = 0
    fields = ','.join(quote(r[1]) for r in columns)
    for row in db.execute('SELECT '+fields+' FROM '+quote(table)+' ORDER BY '+order):
        encoded = pickle.dumps(tuple(row),protocol=4)
        digest.update(len(encoded).to_bytes(8,'big'));digest.update(encoded);count += 1
    return count,digest.hexdigest()


def migrate_file(path):
    path = path.resolve()
    stamp = dt.datetime.now(dt.timezone(dt.timedelta(hours=8))).strftime('%Y%m%d_%H%M%S_%f')
    backup_path = path.with_name(path.stem+'_before_association_columns_'+stamp+path.suffix)
    with contextlib.closing(sqlite3.connect(path.as_uri()+'?mode=rw',uri=True,timeout=30)) as db,db:
        db.execute('PRAGMA foreign_keys=ON');db.execute('BEGIN IMMEDIATE')
        tables = [r[0] for r in db.execute("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name")]
        version = db.execute('PRAGMA user_version').fetchone()[0]
        foreign_keys_before = list(db.execute('PRAGMA foreign_key_check'))
        with backup_path.open('xb'):
            pass
        with contextlib.closing(sqlite3.connect(path.as_uri()+'?mode=ro',uri=True,timeout=30)) as original,contextlib.closing(sqlite3.connect(backup_path)) as backup:
            original.backup(backup)
        changes = normalize_association_columns(db)
        verified = {}
        with contextlib.closing(sqlite3.connect(backup_path.as_uri()+'?mode=ro',uri=True)) as backup:
            for table in tables:
                excluded = MATCH_FLAG_COLUMNS if table == 'items_match' else ()
                before = table_digest(backup,table,excluded);after = table_digest(db,table,excluded)
                if before!=after:
                    raise ValueError('Row values changed in '+table)
                verified[table] = dict(rows=after[0],sha256=after[1])
        if list(db.execute('PRAGMA foreign_key_check'))!=foreign_keys_before:
            raise ValueError('Foreign key check changed after column migration')
        if path.name=='mydb.db' and version==12:
            db.execute('PRAGMA user_version=13')
        elif path.name=='mydb.db' and version==13:
            db.execute('PRAGMA user_version=14')
        if 'run_metadata' in tables:
            db.executemany('INSERT OR REPLACE INTO run_metadata VALUES (?,?)',(
                ('output_schema_version','3'),('association_columns_backup_path',str(backup_path)),
            ))
        if db.execute('PRAGMA integrity_check').fetchone()[0]!='ok':
            raise ValueError('Integrity check failed')
        result = dict(database=str(path),backup=str(backup_path),
                      renamed_columns=[change for change in changes if change[2] is not None],
                      dropped_columns=[change[:2] for change in changes if change[2] is None],
                      verified_tables=verified,old_user_version=version,
                      user_version=db.execute('PRAGMA user_version').fetchone()[0],rows_preserved=True)
    with contextlib.closing(sqlite3.connect(path.as_uri()+'?mode=ro',uri=True)) as db:
        if db.execute('PRAGMA integrity_check').fetchone()[0]!='ok':
            raise ValueError('Integrity check failed')
    result['integrity_check']='ok'
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('databases',type=Path,nargs='*')
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1]/'data'
    reports = [migrate_file(path) for path in args.databases or [root/'mydb.db',root/'result.db']]
    stamp = dt.datetime.now(dt.timezone(dt.timedelta(hours=8))).strftime('%Y%m%d_%H%M%S_%f')
    report_path = root/('association_columns_migration_'+stamp+'.json')
    report_path.write_text(json.dumps(reports,ensure_ascii=False,indent=2)+'\n',encoding='utf-8')
    print(json.dumps([{k:v for k,v in r.items() if k!='verified_tables'} for r in reports],ensure_ascii=False,indent=2))


if __name__=='__main__':
    main()
