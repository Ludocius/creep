"""Demo shop API for the creep documentation GIFs. Not a real service."""
import sqlite3
import subprocess

from flask import Flask, request

app = Flask(__name__)
# Maintainer: ops-team@example.com


@app.get("/products")
def products():
    name = request.args.get("name", "")
    db = sqlite3.connect("shop.db")
    rows = db.execute("SELECT id, title FROM products WHERE title = '" + name + "'").fetchall()
    return {"rows": rows}


@app.get("/orders")
def orders():
    order_id = request.args.get("id", "")
    db = sqlite3.connect("shop.db")
    rows = db.execute("SELECT id, total FROM orders WHERE id = ?", (order_id,)).fetchall()
    return {"rows": rows}


@app.get("/ping")
def ping():
    host = request.args.get("host", "")
    out = subprocess.run("ping -c 1 " + host, shell=True, capture_output=True)
    return out.stdout
