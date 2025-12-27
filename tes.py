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

# ===================== BINARY SEARCH REKURSIF =====================
def binary_search_recursive(arr, keyword, low, high):
    if low > high:
        return []

    mid = (low + high) // 2
    keyword = keyword.lower()
    result = []

    if (keyword in arr[mid]["title"].lower() or
        keyword in arr[mid]["author"].lower() or
        keyword in arr[mid]["description"].lower()):
        result.append(arr[mid])

    result += binary_search_recursive(arr, keyword, low, mid - 1)
    result += binary_search_recursive(arr, keyword, mid + 1, high)

    return result

# ===================== TEST ALGORITMA =====================
def test_algorithms():
    print("n\tSearch(ns)\tPopular(ns)")

    sizes = [10, 50, 100, 200, 500, 1000]

    for n in sizes:
        novels = fetch_novels(n)
        if not novels:
            print("Data novel kosong")
            return

        # ===== SEARCH (sort + recursive search) =====
        novels.sort(key=lambda x: x["title"].lower())

        start_search = time.perf_counter_ns()
        _ = binary_search_recursive(novels, "novel", 0, len(novels) - 1)
        search_time = time.perf_counter_ns() - start_search

        # ===== POPULAR (Bubble Sort) =====
        start_popular = time.perf_counter_ns()
        for i in range(len(novels)):
            for j in range(i + 1, len(novels)):
                if novels[i]["views"] < novels[j]["views"]:
                    novels[i], novels[j] = novels[j], novels[i]
        popular_time = time.perf_counter_ns() - start_popular

        print(f"{len(novels)}\t{search_time}\t\t{popular_time}")

# ===================== MAIN =====================
if __name__ == "__main__":
    test_algorithms()
    cursor.close()
    db.close()
