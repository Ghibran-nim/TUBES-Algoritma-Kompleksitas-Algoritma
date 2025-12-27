import mysql.connector
import time

# ===================== KONFIGURASI DATABASE =====================
db = mysql.connector.connect(
    host="localhost",
    user="root",
    password="",
    database="novelhub"
)

cursor = db.cursor(dictionary=True)

# ===================== AMBIL DATA DARI DB =====================
def fetch_novels(limit):
    query = "SELECT id, title, author, description, views FROM novels"
    if limit > 0:
        query += f" LIMIT {limit}"
    cursor.execute(query)
    return cursor.fetchall()
