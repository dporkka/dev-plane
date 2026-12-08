"""Offline receipt-queue proof. No network, credentials, or merge authority."""
import re
import secrets
import sqlite3
from contextlib import contextmanager

SHA = re.compile(r"[0-9a-f]{40}")

class Queue:
    def __init__(self, path, allowed):
        self.path = path
        self.allowed = frozenset(allowed)
        with self.tx() as db:
            db.execute("""CREATE TABLE IF NOT EXISTS jobs (
                id INTEGER PRIMARY KEY,
                delivery TEXT NOT NULL UNIQUE,
                repo TEXT NOT NULL,
                pr INTEGER NOT NULL,
                base TEXT NOT NULL,
                head TEXT NOT NULL,
                state TEXT NOT NULL DEFAULT 'queued'
                  CHECK(state IN ('queued','running','stale','observed')),
                token TEXT,
                observed_base TEXT,
                observed_head TEXT
            )""")
            db.execute("""CREATE UNIQUE INDEX IF NOT EXISTS one_active_per_repo
                          ON jobs(repo) WHERE state='running'""")

    @contextmanager
    def tx(self):
        db = sqlite3.connect(self.path, timeout=5, isolation_level=None)
        db.row_factory = sqlite3.Row
        try:
            db.execute("BEGIN IMMEDIATE")
            yield db
            db.commit()
        except BaseException:
            db.rollback()
            raise
        finally:
            db.close()

    def validate_repo(self, repo):
        if repo not in self.allowed:
            raise ValueError("repository outside allowlist")

    def enqueue(self, delivery, repo, pr, base, head):
        self.validate_repo(repo)
        if not isinstance(delivery, str) or not delivery or len(delivery)>256:
            raise ValueError("invalid delivery identity")
        if type(pr) is not int or pr<=0 or not self.valid_sha(base) or not self.valid_sha(head):
            raise ValueError("invalid exact PR identity")
        with self.tx() as db:
            old = db.execute("SELECT * FROM jobs WHERE delivery=?", (delivery,)).fetchone()
            if old is not None:
                if (old["repo"],old["pr"],old["base"],old["head"]) != (repo,pr,base,head):
                    raise ValueError("delivery identity conflict")
                return old["id"]
            return db.execute("INSERT INTO jobs(delivery,repo,pr,base,head) VALUES(?,?,?,?,?)",
                              (delivery,repo,pr,base,head)).lastrowid

    @staticmethod
    def valid_sha(value):
        return isinstance(value,str) and SHA.fullmatch(value) is not None

    def claim(self, repo):
        self.validate_repo(repo)
        with self.tx() as db:
            if db.execute("SELECT 1 FROM jobs WHERE repo=? AND state='running'",(repo,)).fetchone():
                return None
            row=db.execute("SELECT * FROM jobs WHERE repo=? AND state='queued' ORDER BY id LIMIT 1",(repo,)).fetchone()
            if row is None:
                return None
            token=secrets.token_hex(32)
            db.execute("UPDATE jobs SET state='running',token=? WHERE id=?",(token,row["id"]))
            return dict(row, state="running", token=token)

    def finish(self, job_id, token, observed_base, observed_head):
        if not self.valid_sha(observed_base) or not self.valid_sha(observed_head):
            raise ValueError("invalid observed identity")
        if not isinstance(token,str) or not token:
            raise ValueError("invalid claim token")
        with self.tx() as db:
            row=db.execute("SELECT * FROM jobs WHERE id=? AND state='running' AND token=?",
                           (job_id,token)).fetchone()
            if row is None:
                raise ValueError("invalid or consumed claim")
            self.validate_repo(row["repo"])
            result="observed" if (row["base"],row["head"])==(observed_base,observed_head) else "stale"
            db.execute("UPDATE jobs SET state=?,token=NULL,observed_base=?,observed_head=? WHERE id=?",
                       (result,observed_base,observed_head,job_id))
            return result

    def count(self):
        with self.tx() as db:
            return db.execute("SELECT COUNT(*) FROM jobs").fetchone()[0]

    def state(self, job_id):
        with self.tx() as db:
            row=db.execute("SELECT repo,state FROM jobs WHERE id=?",(job_id,)).fetchone()
            if row is None:
                raise ValueError("unknown job")
            self.validate_repo(row["repo"])
            return row["state"]
