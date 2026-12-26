// Notes service.
//
// Test fixture for creep. Do not deploy it or run it outside the creep sandbox.

import { scryptSync, timingSafeEqual } from "node:crypto";
import express, { Request, Response } from "express";
import { MongoClient } from "mongodb";

const app = express();
app.use(express.json());

const db = new MongoClient("mongodb://127.0.0.1:27017").db("notes");
const PREVIEW_HOSTS = new Set(["docs.example.com", "wiki.example.com"]);

function verifyPassword(password: string, hash: string, salt: string): boolean {
  const expected = Buffer.from(hash, "hex");
  return timingSafeEqual(scryptSync(password, salt, expected.length), expected);
}

function allowedPreview(raw: string): URL | null {
  let url: URL;
  try {
    url = new URL(raw);
  } catch {
    return null;
  }
  const plain = url.protocol === "https:" && url.port === "" && url.username === "";
  return plain && PREVIEW_HOSTS.has(url.hostname) ? url : null;
}

app.post("/login", async (req: Request, res: Response) => {
  const { username, password } = req.body;
  if (typeof username !== "string" || typeof password !== "string") {
    return res.sendStatus(400);
  }
  const user = await db.collection("users").findOne({ username: username });
  if (!user || !verifyPassword(password, user.passwordHash, user.salt)) {
    return res.sendStatus(401);
  }
  return res.json({ id: String(user._id) });
});

app.get("/notes/preview", async (req: Request, res: Response) => {
  const url = allowedPreview(String(req.query.url ?? ""));
  if (!url) {
    return res.sendStatus(400);
  }
  const reply = await fetch(url, { redirect: "error" });
  const body = await reply.text();
  return res.json({ length: body.length });
});

export default app;
