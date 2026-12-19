"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import type { Role } from "@/lib/types";

const allPermissions = [
  "dashboard.read",
  "catalog.read",
  "catalog.write",
  "subscribers.read",
  "subscribers.write",
  "servers.read",
  "servers.write",
  "epg.read",
  "epg.write",
  "tickets.read",
  "tickets.write",
  "resellers.read",
  "resellers.write",
  "roles.read",
  "roles.write",
  "settings.read",
  "settings.write",
  "devices.read",
  "devices.write",
  "security.read",
  "security.write",
  "radio.read",
  "radio.write",
  "*",
];

export default function RolesPage() {
  const [roles, setRoles] = useState<Role[]>([]);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [saving, setSaving] = useState(false);

  const [name, setName] = useState("");
  const [permissions, setPermissions] = useState<string[]>(["dashboard.read"]);

  const [editingId, setEditingId] = useState<number | null>(null);
  const [editName, setEditName] = useState("");
  const [editPermissions, setEditPermissions] = useState<string[]>([]);

  const load = useCallback(async () => {
    try {
      setRoles(await api<Role[]>("/roles"));
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل الأدوار");
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  function toggle(list: string[], perm: string): string[] {
    return list.includes(perm) ? list.filter((p) => p !== perm) : [...list, perm];
  }

  async function create(e: React.FormEvent) {
    e.preventDefault();
    setSaving(true);
    setError("");
    setNotice("");
    try {
      await api<Role>("/roles", { method: "POST", body: { name, permissions } });
      setName("");
      setPermissions(["dashboard.read"]);
      setNotice("تم إنشاء الدور");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إنشاء الدور");
    } finally {
      setSaving(false);
    }
  }

  function startEdit(role: Role) {
    setEditingId(role.id);
    setEditName(role.name);
    setEditPermissions(role.permissions.includes("*") ? ["*"] : [...role.permissions]);
  }

  async function saveEdit() {
    if (editingId === null) return;
    setError("");
    setNotice("");
    try {
      await api<Role>(`/roles/${editingId}`, {
        method: "PUT",
        body: { name: editName, permissions: editPermissions },
      });
      setEditingId(null);
      setNotice("تم تحديث الدور");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحديث الدور");
    }
  }

  async function remove(role: Role) {
    if (!confirm(`حذف الدور «${role.name}»؟`)) return;
    try {
      await api(`/roles/${role.id}`, { method: "DELETE" });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حذف الدور");
    }
  }

  // Controlled checkbox grid used for both create and edit forms.
  function PermissionGrid({
    value,
    onChange,
  }: {
    value: string[];
    onChange: (next: string[]) => void;
  }) {
    const all = value.includes("*");
    return (
      <div className="flex flex-wrap gap-2">
        {allPermissions.map((p) => {
          const checked = p === "*" ? all : all || value.includes(p);
          return (
            <label
              key={p}
              className={`inline-flex cursor-pointer items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs font-medium ${
                checked ? "border-brand-300 bg-brand-50 text-brand-700" : "border-slate-200 bg-white text-slate-600"
              }`}
            >
              <input
                type="checkbox"
                className="accent-brand-600"
                checked={checked}
                onChange={() => {
                  if (p === "*") {
                    onChange(all ? [] : ["*"]);
                    return;
                  }
                  if (all) {
                    onChange(allPermissions.filter((x) => x !== "*" && x !== p));
                    return;
                  }
                  onChange(toggle(value, p));
                }}
              />
              {p}
            </label>
          );
        })}
      </div>
    );
  }

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">الأدوار والصلاحيات</h1>
        <p className="mt-1 text-sm text-slate-500">إدارة أدوار الموظفين والريسلرين وصلاحياتهم</p>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
      {notice && <p className="mb-4 rounded-xl bg-emerald-50 px-4 py-3 text-sm text-emerald-700">{notice}</p>}

      {editingId !== null && (
        <div className="card mb-6 space-y-4 p-5">
          <div className="text-sm font-semibold text-slate-700">تعديل الدور</div>
          <div className="max-w-sm">
            <label className="label">الاسم</label>
            <input className="input" value={editName} onChange={(e) => setEditName(e.target.value)} />
          </div>
          <div>
            <label className="label">الصلاحيات</label>
            <PermissionGrid value={editPermissions} onChange={setEditPermissions} />
          </div>
          <div className="flex gap-2">
            <button className="btn-primary" onClick={saveEdit}>
              حفظ التعديلات
            </button>
            <button className="btn-ghost" onClick={() => setEditingId(null)}>
              إلغاء
            </button>
          </div>
        </div>
      )}

      <form onSubmit={create} className="card mb-6 space-y-4 p-5">
        <div className="max-w-sm">
          <label className="label">اسم الدور</label>
          <input className="input" value={name} onChange={(e) => setName(e.target.value)} required />
        </div>
        <div>
          <label className="label">الصلاحيات</label>
          <PermissionGrid value={permissions} onChange={setPermissions} />
        </div>
        <button className="btn-primary" disabled={saving}>
          {saving ? "جارٍ الحفظ..." : "إضافة دور"}
        </button>
      </form>

      <div className="card overflow-hidden">
        <div className="overflow-x-auto">
          <table className="table-base">
            <thead>
              <tr>
                <th>#</th>
                <th>الاسم</th>
                <th>الصلاحيات</th>
                <th>الموظفون</th>
                <th>إجراءات</th>
              </tr>
            </thead>
            <tbody>
              {roles.length === 0 && (
                <tr>
                  <td colSpan={5} className="py-10 text-center text-slate-400">
                    لا توجد أدوار
                  </td>
                </tr>
              )}
              {roles.map((r) => (
                <tr key={r.id}>
                  <td className="text-slate-400">{r.id}</td>
                  <td className="font-semibold text-slate-800">{r.name}</td>
                  <td>
                    <div className="flex flex-wrap gap-1">
                      {r.permissions.map((p) => (
                        <span key={p} className="badge-slate">
                          {p}
                        </span>
                      ))}
                    </div>
                  </td>
                  <td>{r.staff_count}</td>
                  <td>
                    <div className="flex flex-wrap gap-1.5">
                      <button className="btn-ghost btn-sm" onClick={() => startEdit(r)}>
                        تعديل
                      </button>
                      <button className="btn-danger btn-sm" onClick={() => remove(r)}>
                        حذف
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
