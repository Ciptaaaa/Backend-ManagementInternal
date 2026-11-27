# Backend — Internal Leave & Reimbursement System

Backend API untuk manajemen cuti & reimbursement internal perusahaan. Dibangun dengan Go, Fiber v3, PostgreSQL, dan Cloudinary.

> Dokumen acuan ada di folder `docs/` (**lokal, tidak masuk repo**): `PRD.md`, `ARCHITECTURE.md`, `RULES.md`, `AGENTS.md`.
> Yang tersedia di repo: `README.md` ini, koleksi Postman, dan seluruh kode.

---

## Status Proyek

```mermaid
%%{init: {'theme':'base','themeVariables':{'primaryColor':'#e0e7ff','primaryTextColor':'#1e293b','primaryBorderColor':'#6366f1','lineColor':'#94a3b8','fontSize':'14px'}}}%%
gantt
    title Roadmap Fase
    dateFormat YYYY-MM-DD
    axisFormat %d %b

    section Fondasi
    Fase 0 - Gate kebijakan HR        :done, f0, 2026-10-28, 1d
    Fase 1 - Auth & User              :done, f1, 2026-10-29, 1d

    section Fitur Inti
    Fase 2 - Cuti & Surat Dokter      :done, f2, 2026-10-29, 2d
    Fase 2b - Holiday Sync            :done, f2b, 2026-10-30, 2d
    Fase 3 - Reimbursement            :done, f3, after f2b, 4d

    section Penyelesaian
    Fase 4 - Notifikasi & Dashboard   :done, f4, after f3, 4d
    Fase 5 - Hardening & Deploy       :done, f5, after f4, 3d
```

| Fase | Cakupan | Status |
|---|---|---|
| **0** | Gate kebijakan HR (3 hari / 7 hari / H-2 / retensi 2 tahun) | ✅ Selesai |
| **1** | Fondasi: config, DB, migration, auth, user CRUD, middleware | ✅ Selesai & merged |
| **2** | Cuti: kebijakan, submit, surat dokter, approve/reject/cancel | ✅ Selesai & merged |
| **2b** | Holiday sync (API Indonesia) + override admin + rekalkulasi | ✅ Selesai & merged |
| **3** | Reimbursement: kategori, lampiran, approve sebagian, mark paid | ✅ Selesai & merged |
| **4** | Email notifier, outbox, jobs terjadwal, dashboard, audit viewer | ✅ Selesai & merged |
| **5** | Hardening, Dockerfile, docker-compose, CI, backup lokal | ✅ Selesai |

### Ringkasan angka

| Metrik | Jumlah |
|---|---|
| Endpoint API | **52** |
| File Go produksi | 83 |
| File test | 38 |
| Migration | 8 |
| Tabel database | 14 |

---

## Arsitektur

### Lapisan (satu arah, wajib)

```mermaid
flowchart TD
    R[routes] --> C[controllers]
    C --> S[services]
    S --> Repo[repository]
    Repo --> M[(models / PostgreSQL)]

    S -.->|interface| ST[storage<br/>FileStorage]
    S -.->|interface| HP[holiday<br/>HolidayProvider]
    S -.->|interface| NT[notifier<br/>Notifier]

    ST -.-> CL[Cloudinary<br/>authenticated]
    HP -.-> API[API Indonesia]
    NT -.-> SMTP[SMTP]

    MW[middleware] -.-> R
    U[utils] -.-> C
    U -.-> S

    style S fill:#e0e7ff,stroke:#6366f1,stroke-width:2px
    style Repo fill:#fef3c7,stroke:#f59e0b,stroke-width:2px
    style M fill:#dcfce7,stroke:#22c55e,stroke-width:2px
```

**Aturan keras:**
- Controller **tidak boleh** query DB — hanya parse request → panggil service
- Service **tidak boleh** import Fiber — tidak tahu HTTP status
- Repository = **satu-satunya** tempat GORM
- `storage`, `holiday`, `notifier` hanya kontrak + implementasi, tidak tahu aturan bisnis

### Struktur folder

```
backend/
├── cmd/server/          # entrypoint + wiring manual
├── config/              # env terketik, validasi gagal-cepat
├── controllers/         # HTTP handler
├── services/            # aturan bisnis (termasuk leave_policy.go)
├── repository/          # semua query GORM
├── models/              # struct tabel + enum
├── dto/                 # kontrak request/response
├── middleware/          # auth, role, rate limit, error handler
├── routes/              # pemetaan URL → controller
├── storage/             # local + cloudinary
├── holiday/             # client API hari libur
├── notifier/            # SMTP & noop notifier
├── jobs/                # scheduler background (notifikasi, sync, retensi)
├── database/
│   ├── migrations/      # 8 migration up/down
│   └── seeds/           # admin, jenis cuti, kategori reimbursement
├── scripts/             # backup.sh & restore.sh (pg_dump -Fc)
├── utils/               # apperror, response, jwt, password
├── tests/integration/   # test PostgreSQL sungguhan
├── Dockerfile
├── docker-compose.yml
└── docs/                # PRD, ARCHITECTURE, RULES, AGENTS, Postman
```

---

## Skema Database

```mermaid
erDiagram
    users ||--o{ refresh_tokens : "punya sesi"
    users ||--o{ leave_balances : "punya saldo"
    users ||--o{ leave_requests : "mengajukan"
    users ||--o{ audit_logs : "aktor"

    leave_types ||--o{ leave_balances : "jenis kuota"
    leave_types ||--o{ leave_requests : "jenis cuti"
    leave_types ||--o{ leave_types : "deduct_from"

    leave_requests ||--o{ leave_attachments : "surat dokter"

    users {
        uuid id PK
        varchar email UK
        varchar role "EMPLOYEE atau ADMIN"
        bool is_active
        bool must_change_password
    }

    refresh_tokens {
        uuid id PK
        varchar token_hash UK
        timestamptz revoked_at
        uuid replaced_by
        varchar revoke_reason
    }

    leave_types {
        uuid id PK
        varchar code UK "ANNUAL atau SICK"
        int annual_quota_days "NULL = tanpa kuota"
        int max_consec_without "3"
        int max_consec_with "NULL atau 7"
        varchar attachment_policy "NONE atau OPTIONAL"
        varchar deduct_policy "ALWAYS atau UNLESS_CERTIFICATE"
        int min_notice_days "ANNUAL=1 (H-1 hari kerja)"
        int certificate_grace_day
    }

    leave_balances {
        uuid id PK
        int year
        int total_quota "HANYA ini yang disimpan"
    }

    leave_requests {
        uuid id PK
        date start_date
        date end_date
        int total_days "hari kerja"
        int deducted_days "cache, diproteksi trigger"
        timestamptz certificate_due_at
        varchar status "PENDING, APPROVED, REJECTED, CANCELLED"
        varchar cancel_reason
        bool duplicate_suspected
    }

    leave_attachments {
        uuid id PK
        varchar storage_public_id
        varchar sha256
        varchar review_status "PENDING_REVIEW, VALID, INVALID"
        timestamptz deleted_at "soft delete saat replace"
        uuid replaced_by_attachment_id
    }

    holidays {
        uuid id PK
        date date UK
        varchar holiday_type "NATIONAL atau COLLECTIVE_LEAVE"
        varchar source "API atau MANUAL"
        bool is_active
        bool is_overridden "dilindungi dari sync"
    }

    holidays_sync_log {
        uuid id PK
        int year
        varchar status "SUCCESS, EMPTY, FAILED"
        bool needs_recalculation
    }

    holiday_year_readiness {
        int year PK
        bool marked_ready "jalur kedua selain sync"
    }

    audit_logs {
        uuid id PK
        varchar action
        jsonb metadata
    }
```

### Kenapa `leave_balances` hanya menyimpan `total_quota`?

Saldo **tidak** disimpan sebagai counter. Yang dihitung setiap saat:

```sql
approved_used    = SUM(deducted_days) WHERE status = 'APPROVED'
pending_reserved = SUM(deducted_days) WHERE status = 'PENDING'
remaining        = total_quota - approved_used - pending_reserved
```

Alasan: counter mudah menjadi tidak sinkron. Dengan cara ini, reject/cancel/upload surat **otomatis** mengembalikan saldo tanpa job tambahan.

`deducted_days` sendiri adalah cache dari `f(total_days, surat aktif)`. Agar tidak bisa basi, ada **trigger PostgreSQL** yang menolak penulisan tanpa `SET LOCAL bob.tx_token` — hanya service yang boleh menulis.

---

## Alur Utama

### 1. Submit Cuti

```mermaid
sequenceDiagram
    autonumber
    actor K as Karyawan
    participant API as Controller
    participant S as LeaveService
    participant P as leave_policy
    participant DB as PostgreSQL
    participant CL as Cloudinary

    K->>API: POST /leave-requests (multipart)
    API->>S: Submit(input)

    S->>DB: load holidays tahun terkait
    alt data libur belum ada
        S-->>K: 409 HOLIDAYS_NOT_LOADED
    end

    S->>P: Evaluate() pra-cek
    P-->>S: total_days, deducted_days, streak

    opt ada surat dokter
        S->>CL: upload (authenticated)
        CL-->>S: public_id
    end

    S->>DB: BEGIN + SET LOCAL bob.tx_token
    S->>DB: INSERT leave_balances ON CONFLICT DO NOTHING
    S->>DB: SELECT ... FOR UPDATE (lock saldo)
    S->>P: Evaluate() ULANG di dalam lock
    S->>DB: SELECT Summary (saldo terkini)
    alt deducted > remaining
        S-->>K: 422 INSUFFICIENT_LEAVE_BALANCE
    end
    S->>DB: INSERT leave_requests (+ attachment + audit)
    Note over DB: EXCLUDE constraint menolak overlap
    S->>DB: COMMIT

    alt gagal
        S->>CL: hapus file (best effort)
    end
    S-->>K: 201 leave request
```

**Kenapa evaluate dua kali?** Pra-cek agar gagal cepat sebelum upload. Evaluasi kedua di dalam lock agar dua submit bersamaan tidak berebut sisa kuota.

### 2. Surat Dokter — Replace

```mermaid
flowchart TD
    A[POST /requests/:id/certificates] --> B{Status PENDING/APPROVED?}
    B -->|tidak| Z1[409 INVALID_STATUS_TRANSITION]
    B -->|ya| C{Surat aktif = VALID?}
    C -->|ya| Z2[409 CERTIFICATE_ALREADY_VALID]
    C -->|tidak| D{Now > certificate_due_at?}
    D -->|ya| Z3[409 CERTIFICATE_DEADLINE_PASSED]
    D -->|tidak| E[Validasi gambar<br/>sniff + decode penuh + dimensi]
    E --> F[Upload ke Cloudinary]
    F --> G[Deteksi duplikat via SHA-256]
    G --> H[BEGIN TX + lock saldo]
    H --> I{Surat lama ada?}
    I -->|ya| J[Soft delete by ID<br/>cek RowsAffected == 1]
    J -->|0 baris| Z4[409 CERTIFICATE_REPLACED_CONCURRENTLY]
    J -->|1 baris| K[INSERT surat baru PENDING_REVIEW]
    I -->|tidak| K
    K --> L[Update deducted_days = 0]
    L --> M[COMMIT]
    M --> N[Hapus file lama di storage]

    style S fill:#e0e7ff
```

Satu surat aktif per pengajuan dipaksa oleh **partial unique index** di database, bukan hanya kode.

### 3. Saldo & Siklus Pengajuan

```mermaid
stateDiagram-v2
    [*] --> PENDING : submit<br/>(saldo ditahan)
    PENDING --> APPROVED : admin approve
    PENDING --> REJECTED : admin reject<br/>(wajib alasan)
    PENDING --> CANCELLED : pemilik / admin / user nonaktif
    APPROVED --> CANCELLED : sebelum start_date

    PENDING --> PENDING : unggah surat<br/>deducted_days → 0
    APPROVED --> APPROVED : nilai surat<br/>VALID → 0, INVALID → total_days

    note right of PENDING
        pending_reserved bertambah
    end note
    note right of APPROVED
        approved_used bertambah
        saldo tidak boleh minus
        tanpa confirm_negative_balance
    end note
    note right of CANCELLED
        saldo kembali otomatis
    end note
```

### 4. Autentikasi & Refresh Token

```mermaid
sequenceDiagram
    autonumber
    actor U as Browser
    participant A as AuthService
    participant DB as refresh_tokens

    U->>A: POST /auth/login
    A->>DB: simpan hash(refresh)
    A-->>U: access token (15m) + cookie refresh (7d)

    U->>A: POST /auth/refresh
    A->>DB: cari hash
    alt token masih aktif
        A->>DB: revoke lama + insert baru (rotasi)
        A-->>U: access baru + cookie baru
    else dipakai ulang DALAM 60 detik
        Note over A: anggap 2 tab / mobile+laptop
        A-->>U: access baru saja (cookie tetap)
    else dipakai ulang DI LUAR 60 detik
        A->>DB: revoke SEMUA token user
        Note over A: audit REFRESH_TOKEN_REUSE
        A-->>U: 401 (sesi diakhiri)
    end
```

Grace window mencegah user ter-logout karena membuka dua tab, tanpa mengorbankan deteksi pencurian token.

### 5. Sinkronisasi Hari Libur

```mermaid
flowchart LR
    subgraph Pemicu
        T1[Job terjadwal<br/>Fase 4]
        T2[Admin:<br/>POST /admin/holidays/sync]
    end

    subgraph Provider
        API[API Indonesia<br/>2 kredit/request]
    end

    subgraph Lokal
        DB[(tabel holidays)]
        LOG[(holidays_sync_log)]
    end

    subgraph Dipakai
        LP[leave_policy<br/>hitung hari kerja]
    end

    T1 --> API
    T2 --> API
    API -->|valid| DB
    API -->|kosong/error| LOG
    DB --> LP
    LP --> REQ[Preview & Submit]

    REQ -.->|TIDAK PERNAH| API

    style API fill:#fee2e2,stroke:#ef4444
    style DB fill:#dcfce7,stroke:#22c55e
    style LOG fill:#fef3c7,stroke:#f59e0b
```

**Penting:** request karyawan **tidak pernah** memanggil provider. Data dibaca dari PostgreSQL lokal. 11 karyawan membuka aplikasi 100× sehari = **0 kredit**.

Kredit hanya terpakai saat sync: 2 request × 12 bulan = 48 kredit/tahun. Bonus 3.000 kredit ≈ 62 tahun.

---

## Endpoint API

Base URL: `/api/v1` · Auth: `Authorization: Bearer <access_token>`

### Publik

| Method | Path | Keterangan |
|---|---|---|
| GET | `/health` | Health check |
| POST | `/auth/login` | Login (rate limit IP+email, body ≤ 64 KiB) |
| POST | `/auth/refresh` | Rotasi refresh token + grace window |

### Terautentikasi

| Method | Path | Keterangan |
|---|---|---|
| POST | `/auth/logout` | Cabut refresh token |
| GET | `/auth/me` | Profil user |
| PATCH | `/auth/change-password` | Ganti password (semua sesi dicabut) |
| GET | `/leave/types` | Jenis cuti + parameter kebijakan |
| GET | `/leave/balances/me?year=` | Saldo cuti |
| POST | `/leave/requests/preview` | Pratinjau tanpa menyimpan |
| POST | `/leave/requests` | Submit cuti (multipart) |
| GET | `/leave/requests/me` | Daftar pengajuan sendiri |
| GET | `/leave/requests/:id` | Detail (karyawan: `conflicts_count`, admin: `conflicts`) |
| POST | `/leave/requests/:id/certificates` | Susulkan / ganti surat |
| GET | `/leave/requests/:id/certificates/:attachmentId` | Stream file surat dokter (pemilik / ADMIN) |
| PATCH | `/leave/requests/:id/cancel` | Batalkan |
| GET | `/holidays` | Hari libur |
| GET | `/reimbursement-categories` | Kategori reimbursement aktif |
| POST | `/reimbursements` | Submit reimbursement (multipart 1–5 struk) |
| GET | `/reimbursements/me` | Daftar reimbursement sendiri |
| GET | `/reimbursements/:id` | Detail reimbursement + lampiran |
| GET | `/reimbursements/:id/attachments/:attachmentId` | Stream file struk (pemilik / ADMIN) |
| PATCH | `/reimbursements/:id/cancel` | Batalkan pengajuan `PENDING` |
| GET | `/dashboard/me` | Ringkasan saldo, pending cuti & reimbursement |

### Admin

| Method | Path | Keterangan |
|---|---|---|
| GET/POST | `/users` | List & buat user |
| GET/PATCH | `/users/:id` | Detail & ubah |
| PATCH | `/users/:id/status` | Aktif/nonaktif (proteksi min 2 admin) |
| POST | `/users/:id/reset-password` | Reset password |
| GET | `/admin/leave/requests` | Semua pengajuan + filter |
| POST | `/admin/leave/requests/recalculate` | Rekalkulasi cuti per tahun |
| PATCH | `/admin/leave/requests/:id/approve` | Setujui (`confirm_negative_balance`) |
| PATCH | `/admin/leave/requests/:id/reject` | Tolak (alasan wajib) |
| PATCH | `/admin/leave/requests/:id/cancel` | Batalkan (alasan wajib) |
| PATCH | `/admin/leave/requests/:id/certificates/:attachmentId/review` | Nilai surat |
| POST | `/admin/holidays/sync?year=` | Sinkronisasi |
| POST | `/admin/holidays/readiness` | Tandai tahun siap (tanpa provider) |
| DELETE | `/admin/holidays/readiness/:year` | Batalkan penandaan |
| GET | `/admin/holidays/sync-logs` | Riwayat sinkronisasi |
| POST/PATCH/DELETE | `/admin/holidays` | CRUD hari libur + override |
| GET | `/admin/reimbursements` | Semua pengajuan reimbursement + filter |
| PATCH | `/admin/reimbursements/:id/approve` | Setujui penuh/sebagian (`approved_amount`) |
| PATCH | `/admin/reimbursements/:id/reject` | Tolak (alasan wajib) |
| PATCH | `/admin/reimbursements/:id/cancel` | Batalkan `PENDING`/`APPROVED` |
| PATCH | `/admin/reimbursements/:id/mark-paid` | Tandai `PAID` (`paid_at` valid) |
| GET/POST | `/admin/reimbursement-categories` | List & buat kategori |
| PATCH | `/admin/reimbursement-categories/:id` | Ubah kategori |
| GET | `/admin/dashboard` | Statistik admin + banner `needs_recalculation` |
| GET | `/admin/audit-logs` | Audit log viewer |
| GET | `/admin/notifications` | Daftar notifikasi gagal kirim |
| POST | `/admin/notifications/:id/resend` | Jadwalkan kirim ulang notifikasi |

Collection siap import: [`docs/postman-collection.json`](docs/postman-collection.json) — 63 request dalam 10 folder, variabel & script otomatis.
Panduan langkah demi langkah tersedia lokal di `docs/POSTMAN-TESTING.md`.

---

## Aturan Bisnis Kunci

| Aturan | Nilai | Sumber data |
|---|---|---|
| Kuota cuti tahunan | 12 hari/tahun | `leave_types.annual_quota_days` |
| Batas beruntun cuti tahunan | 3 hari kerja | `max_consec_without_certificate` |
| Batas beruntun sakit | 3 tanpa surat / 7 dengan surat | `max_consec_without` / `max_consec_with` |
| Minimal notis cuti tahunan | **H-1 hari kerja** | `min_notice_days` |
| Backdate sakit | 1 hari (hari ini / kemarin) | `backdate_days` |
| Batas unggah surat | Akhir H+1 pukul 23:59 WIB | `certificate_grace_days` |
| Saldo minus | Hanya dengan konfirmasi admin | — |
| Retensi surat dokter | 2 tahun (Fase 4) | `CERTIFICATE_RETENTION_YEARS` |

### `NULL` ≠ `0`

`max_consec_with_certificate = NULL` berarti **batas tidak berlaku**.
`= 0` berarti **batas nol** (semua pengajuan ditolak).

Seeder menulis `NULL` untuk `ANNUAL`. Dilarang `COALESCE(..., 0)`.

### Streak dihitung atas himpunan hari kerja

- Jumat + Senin = **bersambung** (Sabtu–Minggu bukan hari kerja)
- Jumat + Selasa = **tidak bersambung** (Senin adalah celah)

---

## Menjalankan

### Prasyarat

- Go 1.26+
- PostgreSQL 15+
- Cloudinary account (untuk lampiran di staging/production)
- API key [apiindonesia.id](https://docs.apiindonesia.id/#hari-libur) (hari libur)

### Langkah

```bash
# 1. Dependency
go mod download

# 2. Konfigurasi
cp .env.example .env
# isi DB_*, JWT_SECRET (min 32 char), CLOUDINARY_*, HOLIDAY_API_KEY

# 3. Migration
migrate -path database/migrations -database "$DB_URL" up

# 4. Seed admin + jenis cuti
RUN_SEED=true go run ./cmd/server

# 5. Jalankan
go run ./cmd/server

# Atau via Docker Compose (postgres + migrate + holidayapi internal + backend)
docker compose up -d --build
```

### Backup & Restore Lokal

```bash
DB_URL="postgres://..." ./scripts/backup.sh
DB_URL="postgres://..." ./scripts/restore.sh ./backups/backup_xxx.dump
```

### Perintah umum

```bash
go build ./...          # build
go vet ./...            # static check
go test ./...           # unit test
gofmt -l .              # cek format

# Integration test (PostgreSQL sungguhan)
TEST_DB_URL="postgres://user:pass@localhost:5432/db_test?sslmode=disable" \
  go test -tags=integration ./tests/integration/...
```

### Environment wajib

| Variabel | Catatan |
|---|---|
| `DB_HOST`, `DB_USER`, `DB_NAME` | gagal start bila kosong |
| `JWT_SECRET` | minimal 32 karakter |
| `DB_SSLMODE` | `verify-full` wajib di staging/production |
| `STORAGE_DRIVER` | `local` (dev) / `cloudinary` (produksi) |
| `HOLIDAY_PROVIDER` | `apiindonesia` / `none` |
| `HOLIDAY_API_KEY` | wajib bila provider `apiindonesia` |

Konfigurasi **gagal saat start** bila ada nilai tidak valid — tidak diam-diam memakai default.

---

## Keamanan

| Kontrol | Implementasi |
|---|---|
| Password | bcrypt cost 12, min 10 karakter + huruf + angka |
| Anti-enumerasi login | Pesan identik + dummy hash compare |
| Access token | JWT HS256, 15 menit, algoritma diverifikasi eksplisit |
| Refresh token | Hash SHA-256 di DB, rotasi tiap pakai, grace 60 detik, reuse → revoke semua |
| Isolasi data | Setiap query karyawan difilter `user_id = actorID`; akses orang lain → `404` |
| Pemisahan tugas | Admin tidak bisa approve/nilai pengajuannya sendiri |
| Lampiran | Cloudinary `authenticated`, URL tidak pernah dikirim ke client |
| Upload | Sniff bytes + decode penuh + dimensi min/maks + SHA-256 |
| Rate limit | Login IP+email (5/menit), refresh IP (60/menit), bounded memory |
| Body limit | 64 KiB untuk auth, 25,5 MB untuk multipart |
| Path traversal | `os.Root` + validasi per segmen |
| Audit log | Semua aksi sensitif, retensi 2 tahun |

---

## Testing

| Jenis | Jumlah | Mencakup |
|---|---|---|
| Unit — `leave_policy` | 25 | H-2 hari kerja, streak, `NULL` vs `0`, batas 3/7 |
| Unit — service | 30 | Auth, refresh grace/reuse, saldo, approve, holiday sync |
| Unit — storage | 20 | Validasi gambar, traversal, symlink, Windows path |
| Unit — config | 21 | Durasi/angka invalid, SSL produksi, Cloudinary |
| Unit — middleware | 18 | Rate limiter, skenario serangan, body limit |
| Integration — PostgreSQL | 15 | EXCLUDE overlap, trigger `bob.tx_token`, rollback, konkurensi |

---

## Kejadian Penting (Bug yang Ditemukan & Diperbaiki)

Dicatat agar tidak terulang.

| Bug | Dampak | Perbaikan |
|---|---|---|
| BodyLimit 1 MB vs upload 5 MB | Upload > 1 MB gagal | Batas diturunkan dari konstanta |
| `/auth/login` menerima 6 MB | DoS tanpa autentikasi | Batas 64 KiB khusus auth |
| `c.GetCookie` Fiber v3 baca response | Refresh selalu gagal | Pakai `c.Cookies()` |
| Race rotasi refresh token | User logout tak sengaja | Dianggap grace hit |
| `.gitignore "*md"` | Folder `cmd/` ikut ter-ignore | `*.md` + `/server` |
| `EXTRACT(YEAR FROM date)` | Seq Scan, index mati | Range tanggal (Index Scan) |
| `LoadedYears` cek "ada baris" | 1 hari libur dianggap tahun lengkap | Wajib log SUCCESS / readiness |
| **Approve tanpa cek saldo** | **Saldo minus tanpa konfirmasi** | `409 NEGATIVE_BALANCE_CONFIRMATION_REQUIRED` |
| `SoftDeleteActive` per request | Replace bersamaan saling hapus | Filter by ID + cek RowsAffected |
| `deducts_quota` banding `"NONE"` | Selalu `true` | Konstanta enum |
| `time.Parse` = UTC | Backdate sakit meleset 1 hari | `ParseInLocation` WIB |

---

## Kontribusi

Aturan lengkap ada di `docs/AGENTS.md` (lokal). Ringkas:

1. Branch dari `development`: `feat/<nama>`, `fix/<nama>`
2. **Review → test → build** sebelum commit
3. Commit atomik (Conventional Commits), satu perubahan logis per commit
4. **Dilarang push ke `main`** — selalu lewat Pull Request
5. Komentar minimal, hanya untuk menjelaskan **mengapa**

```bash
git checkout development && git pull
git checkout -b feat/<nama>
# ... kerjakan ...
gofmt -l . && go vet ./... && go test ./...
git add <file-spesifik>       # jangan git add -A
git commit -m "feat(scope): ringkasan"
git push -u origin feat/<nama>
gh pr create --base development --head feat/<nama>
```
