import contextlib
import sqlite3
import tempfile
import unittest
from pathlib import Path

from normalize_association_columns import has_legacy_columns, migrate_file, normalize_association_columns


class MatchFlagMigrationTests(unittest.TestCase):
    def test_backup_and_preserved_columns_are_verified(self):
        with tempfile.TemporaryDirectory() as tmp:
            source = Path(tmp) / 'mydb.db'
            with contextlib.closing(sqlite3.connect(source)) as db, db:
                db.executescript('''
                    PRAGMA user_version=13;
                    CREATE TABLE items(id INTEGER PRIMARY KEY,title TEXT,extra BLOB);
                    INSERT INTO items VALUES(1,'unchanged',X'0001');
                    CREATE TABLE items_match(item_id INTEGER,folder TEXT,files_inside INTEGER,is_primary INTEGER,isPrimary INTEGER);
                    CREATE INDEX idx_items_match_item_id ON items_match(item_id);
                    INSERT INTO items_match VALUES(1,'duplicate',3,1,0),(1,'duplicate',7,0,1),(999,'orphan',NULL,0,0);
                ''')
            result = migrate_file(source)
            self.assertTrue(result['rows_preserved'])
            self.assertEqual(result['user_version'], 14)
            self.assertEqual(result['integrity_check'], 'ok')
            self.assertEqual(result['verified_tables']['items_match']['rows'], 3)
            self.assertEqual(len(result['dropped_columns']), 2)
            with contextlib.closing(sqlite3.connect(result['backup'])) as backup:
                self.assertIn('is_primary', [r[1] for r in backup.execute('PRAGMA table_info(items_match)')])
                self.assertEqual(backup.execute('PRAGMA user_version').fetchone()[0], 13)
            with contextlib.closing(sqlite3.connect(source)) as db, db:
                self.assertEqual(db.execute('SELECT * FROM items_match ORDER BY rowid').fetchall(), [(1,'duplicate',3),(1,'duplicate',7),(999,'orphan',None)])
                self.assertEqual(db.execute('SELECT * FROM items').fetchall(), [(1,'unchanged',b'\x00\x01')])
                self.assertFalse(has_legacy_columns(db))
                self.assertEqual(normalize_association_columns(db), [])

    def test_failed_drop_rolls_back_column_rename_and_version(self):
        with tempfile.TemporaryDirectory() as tmp:
            source = Path(tmp) / 'mydb.db'
            with contextlib.closing(sqlite3.connect(source)) as db, db:
                db.executescript('''
                    PRAGMA user_version=13;
                    CREATE TABLE items_match(itemId INTEGER,folder TEXT,is_primary INTEGER);
                    CREATE INDEX match_flag_index ON items_match(is_primary);
                    INSERT INTO items_match VALUES(1,'folder',1);
                ''')
            with self.assertRaises(sqlite3.OperationalError):
                migrate_file(source)
            with contextlib.closing(sqlite3.connect(source)) as db:
                self.assertEqual(db.execute('PRAGMA user_version').fetchone()[0], 13)
                self.assertEqual([r[1] for r in db.execute('PRAGMA table_info(items_match)')], ['itemId','folder','is_primary'])
                self.assertEqual(db.execute('SELECT * FROM items_match').fetchall(), [(1,'folder',1)])


if __name__ == '__main__':
    unittest.main()
