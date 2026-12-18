from fastapi import FastAPI
from fastapi.responses import HTMLResponse

app = FastAPI()


@app.get("/", response_class=HTMLResponse)
def index() -> str:
    return "<main style='font-family:system-ui;padding:48px'><h1>It works.</h1><p>This FastAPI app was deployed with Slipway.</p></main>"


@app.get("/api/db")
def db() -> dict:
    import os

    url = os.environ.get("DATABASE_URL")
    if not url:
        return {"database": "not configured; run `slipway db create`"}
    import psycopg

    with psycopg.connect(url) as conn, conn.cursor() as cur:
        cur.execute("select version()")
        return {"database": cur.fetchone()[0]}
