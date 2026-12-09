import logging
import os
import threading
import time
from datetime import datetime

from fastapi import FastAPI, HTTPException, Query
from parser import get_yandex_tickets

logging.basicConfig(
    level=logging.INFO,
    format="%(asctime)s [%(levelname)s] %(message)s",
)
logger = logging.getLogger(__name__)

app = FastAPI(title="Trainsales Parser API")
lock = threading.Lock()

CACHE_TTL_SECONDS = int(os.getenv("CACHE_TTL_SECONDS", "60"))

# Ключ: (from_city, to_city, date) -> Значение: (timestamp, trains)
cache: dict[tuple[str, str, str], tuple[float, list]] = {}


@app.get("/health")
def health():
    return {
        "status": "ok",
        "cache_ttl_seconds": CACHE_TTL_SECONDS,
    }


@app.get("/tickets")
def search_tickets(
    from_city: str = Query(..., min_length=2),
    to_city: str = Query(..., min_length=2),
    date: str = Query(..., pattern=r"^\d{4}-\d{2}-\d{2}$"),
):
    from_city = from_city.strip()
    to_city = to_city.strip()

    try:
        datetime.strptime(date, "%Y-%m-%d")
    except ValueError:
        raise HTTPException(
            status_code=400,
            detail="Некорректная дата, нужен формат YYYY-MM-DD",
        )

    cache_key = (from_city.lower(), to_city.lower(), date)

    with lock:
        cached = cache.get(cache_key)
        if cached and (time.monotonic() - cached[0]) < CACHE_TTL_SECONDS:
            logger.info("Отдаю из кэша: %s -> %s (%s)", from_city, to_city, date)
            return {"trains": cached[1], "cached": True}

        logger.info("Запускаю парсер: %s -> %s (%s)", from_city, to_city, date)
        try:
            trains = get_yandex_tickets(from_city, to_city, date)
        except Exception as exc:
            logger.exception("Ошибка при парсинге %s -> %s (%s)", from_city, to_city, date)
            raise HTTPException(status_code=502, detail=f"Ошибка парсера: {exc}")

        cache[cache_key] = (time.monotonic(), trains)
        return {"trains": trains, "cached": False}