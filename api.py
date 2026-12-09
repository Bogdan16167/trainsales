import json
import threading
from pathlib import Path
from fastapi import FastAPI
from parser import get_yandex_tickets

app = FastAPI()
lock = threading.Lock()

USE_MOCK = False
MOCK_FILE = Path(__file__).parent / "mock_tickets.json"


@app.get("/tickets")
def search_tickets(from_city: str, to_city: str, date: str):
    if USE_MOCK:
        return json.loads(MOCK_FILE.read_text(encoding="utf-8"))

    with lock:
        trains = get_yandex_tickets(from_city, to_city, date)
    return {"trains": trains}