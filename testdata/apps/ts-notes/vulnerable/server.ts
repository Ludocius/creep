// Notes service.
//
// Test fixture for creep. Do not deploy it or run it outside the creep sandbox.

import express, { Request, Response } from "express";
import { MongoClient } from "mongodb";

const app = express();
app.use(express.json());

const db = new MongoClient("mongodb://127.0.0.1:27017").db("notes");

app.post("/login", async (req: Request, res: Response) => {
  const { username, password } = req.body;
  const user = await db.collection("users").findOne({ username: username, password: password });
  if (!user) {
    return res.sendStatus(401);
  }
  return res.json({ id: String(user._id) });
});

app.get("/notes/preview", async (req: Request, res: Response) => {
  const url = String(req.query.url ?? "");
  const reply = await fetch(url);
  const body = await reply.text();
  return res.json({ length: body.length });
});

export default app;
