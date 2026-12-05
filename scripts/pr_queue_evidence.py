"""Offline authenticated observation queue; no production keys or mutation authority."""
import hashlib, hmac, json, time, re
from pr_queue_controller import Queue

def canonical(x):
    return json.dumps(x,sort_keys=True,separators=(",",":"),ensure_ascii=True,allow_nan=False).encode()

class EvidenceQueue(Queue):
    def __init__(self,path,allowed,keys,clock=time.time):
        super().__init__(path,allowed)
        self.keys={k:bytes(v) for k,v in keys.items()}
        if set(self.keys)!={"intake","reconciler","observer"} or any(len(k)<32 for k in self.keys.values()) or len(set(self.keys.values()))!=3:
            raise ValueError("distinct fixture authorities required")
        self.clock=clock
        with self.tx() as db:
            db.execute("""CREATE TABLE IF NOT EXISTS evidence
                (issuer TEXT NOT NULL, nonce TEXT NOT NULL, digest TEXT NOT NULL,
                 result TEXT NOT NULL, PRIMARY KEY(issuer,nonce))""")

    def verify(self,x,sig,kind,issuer,fields):
        if not isinstance(x,dict) or set(x)!=set(fields) or x.get("kind")!=kind or x.get("issuer")!=issuer:
            raise ValueError("invalid evidence schema or role")
        # Snapshot canonical bytes and parse once before using any values.
        raw=canonical(x)
        x=json.loads(raw)
        if not isinstance(sig,str) or not hmac.compare_digest(hmac.new(self.keys[issuer],raw,hashlib.sha256).hexdigest(),sig):
            raise ValueError("invalid evidence signature")
        self.check_lifetime(x)
        if not isinstance(x["nonce"],str) or not re.fullmatch(r"[A-Za-z0-9_-]{1,128}",x["nonce"]):
            raise ValueError("invalid nonce")
        self.validate_repo(x["repo"])
        if type(x["number"]) is not int or x["number"]<=0 or not self.valid_sha(x["baseSha"]) or not self.valid_sha(x["head"]):
            raise ValueError("invalid candidate identity")
        return x,hashlib.sha256(raw).hexdigest()

    def check_lifetime(self,x):
        now=self.clock()
        if type(x["issued"]) is not int or type(x["expires"]) is not int or not x["issued"]<=now<x["expires"] or not 0<x["expires"]-x["issued"]<=300:
            raise ValueError("invalid evidence lifetime")

    @staticmethod
    def prior(db,x,digest):
        row=db.execute("SELECT digest,result FROM evidence WHERE issuer=? AND nonce=?",(x["issuer"],x["nonce"])).fetchone()
        if row is None: return None
        if row["digest"]!=digest: raise ValueError("nonce equivocation")
        return row["result"]

    @staticmethod
    def record(db,x,digest,result):
        db.execute("INSERT INTO evidence VALUES(?,?,?,?)",(x["issuer"],x["nonce"],digest,str(result)))

    def enqueue(self,*args,**kwargs):
        raise ValueError("unsigned intake forbidden")

    def finish(self,*args,**kwargs):
        raise ValueError("unsigned observation forbidden")

    def admit(self,x,sig):
        x,digest=self.verify(x,sig,"intake","intake","issuer nonce issued expires kind repo number baseSha head base action draft".split())
        return self._admit_verified(x,digest)

    def admit_webhook(self,event,row,x,sig,repository_mapping):
        fields="issuer nonce issued expires kind repo number baseSha head base action draft eventDigest planDigest".split()
        x,digest=self.verify(x,sig,"webhook","intake",fields)
        raw_event,raw_row=canonical(event),canonical(row)
        if len(raw_event)>2**20 or len(raw_row)>2**16:
            raise ValueError("evidence too large")
        if hashlib.sha256(raw_event).hexdigest()!=x["eventDigest"] or hashlib.sha256(raw_row).hexdigest()!=x["planDigest"]:
            raise ValueError("event or plan not bound")
        event,row=json.loads(raw_event),json.loads(raw_row)
        try:
            payload=event["payload"]
            pr=payload["pull_request"]
            base,head=pr["base"],pr["head"]
            fields=("number","head","base","draft","action","baseSha")
            if (event["source"]!="github" or event["event_type"]!="pull_request" or event["delivery_id"]!=x["nonce"] or
                repository_mapping.get(event["repository_id"])!=x["repo"] or payload["action"] not in {"opened","reopened","synchronize","ready_for_review"} or
                payload["repository"]["full_name"]!=x["repo"] or payload["number"]!=x["number"] or
                base["repo"]["full_name"]!=x["repo"] or head["repo"]["full_name"]!=x["repo"] or
                base["ref"]!=x["base"] or base["sha"]!=x["baseSha"] or head["sha"]!=x["head"] or pr["draft"] is not False or
                row["baseRepo"]!=x["repo"] or row["headRepo"]!=x["repo"] or row["headRef"]!=head["ref"] or
                any(row[k]!=x[k] for k in fields) or row["draft"] is not False):
                raise ValueError("event/plan identity mismatch")
        except (KeyError,TypeError,AttributeError) as err:
            raise ValueError("malformed webhook or plan") from err
        return self._admit_verified(x,digest)

    def _admit_verified(self,x,digest):
        if x["base"]!="main" or x["action"]!="verify-release-gates" or x["draft"] is not False:
            raise ValueError("ineligible scheduler row")
        with self.tx() as db:
            self.check_lifetime(x)
            old=self.prior(db,x,digest)
            if old is not None: return int(old)
            delivery="evidence:"+x["nonce"]
            row=db.execute("SELECT * FROM jobs WHERE delivery=?",(delivery,)).fetchone()
            if row is not None: raise ValueError("delivery namespace collision")
            jid=db.execute("INSERT INTO jobs(delivery,repo,pr,base,head) VALUES(?,?,?,?,?)",
                (delivery,x["repo"],x["number"],x["baseSha"],x["head"])).lastrowid
            self.record(db,x,digest,jid)
            return jid

    def recover(self,x,sig):
        x,digest=self.verify(x,sig,"recover","reconciler","issuer nonce issued expires kind repo number baseSha head job claim observedBase observedHead noMutation".split())
        if x["noMutation"] is not True or type(x["job"]) is not int or not isinstance(x["claim"],str) or not re.fullmatch("[0-9a-f]{64}",x["claim"]) or not self.valid_sha(x["observedBase"]) or not self.valid_sha(x["observedHead"]):
            raise ValueError("invalid recovery observation")
        with self.tx() as db:
            self.check_lifetime(x)
            old=self.prior(db,x,digest)
            if old is not None: return old
            row=db.execute("SELECT * FROM jobs WHERE id=? AND state='running'",(x["job"],)).fetchone()
            if row is None or (row["repo"],row["pr"],row["base"],row["head"])!=(x["repo"],x["number"],x["baseSha"],x["head"]) or not hmac.compare_digest(hashlib.sha256(row["token"].encode()).hexdigest(),x["claim"]):
                raise ValueError("claim not matched")
            result="queued" if (row["base"],row["head"])==(x["observedBase"],x["observedHead"]) else "stale"
            db.execute("UPDATE jobs SET state=?,token=NULL,observed_base=?,observed_head=? WHERE id=?",
                (result,x["observedBase"],x["observedHead"],x["job"]))
            self.record(db,x,digest,result)
            return result

    def observe(self,x,sig):
        x,digest=self.verify(x,sig,"observe","observer","issuer nonce issued expires kind repo number baseSha head job claim observedBase observedHead".split())
        if type(x["job"]) is not int or not isinstance(x["claim"],str) or not re.fullmatch("[0-9a-f]{64}",x["claim"]) or not self.valid_sha(x["observedBase"]) or not self.valid_sha(x["observedHead"]):
            raise ValueError("invalid completion observation")
        with self.tx() as db:
            self.check_lifetime(x)
            old=self.prior(db,x,digest)
            if old is not None: return old
            row=db.execute("SELECT * FROM jobs WHERE id=? AND state='running'",(x["job"],)).fetchone()
            if row is None or (row["repo"],row["pr"],row["base"],row["head"])!=(x["repo"],x["number"],x["baseSha"],x["head"]) or not hmac.compare_digest(hashlib.sha256(row["token"].encode()).hexdigest(),x["claim"]):
                raise ValueError("claim not matched")
            result="observed" if (row["base"],row["head"])==(x["observedBase"],x["observedHead"]) else "stale"
            db.execute("UPDATE jobs SET state=?,token=NULL,observed_base=?,observed_head=? WHERE id=?",
                (result,x["observedBase"],x["observedHead"],x["job"]))
            self.record(db,x,digest,result)
            return result
