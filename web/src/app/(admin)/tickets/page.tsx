"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import type { Subscriber, Ticket } from "@/lib/types";

const statusLabels: Record<string, string> = {
  open: "مفتوحة",
  answered: "تم الرد",
  closed: "مغلقة",
};

const priorityLabels: Record<string, string> = {
  low: "منخفضة",
  normal: "عادية",
  high: "عالية",
};

export default function TicketsPage() {
  const [tickets, setTickets] = useState<Ticket[]>([]);
  const [subscribers, setSubscribers] = useState<Subscriber[]>([]);
  const [selected, setSelected] = useState<Ticket | null>(null);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [saving, setSaving] = useState(false);

  const [subject, setSubject] = useState("");
  const [body, setBody] = useState("");
  const [priority, setPriority] = useState("normal");
  const [subscriberId, setSubscriberId] = useState("");

  const [reply, setReply] = useState("");

  const load = useCallback(async () => {
    try {
      const [list, subs] = await Promise.all([
        api<Ticket[]>("/tickets"),
        api<Subscriber[]>("/subscribers").catch(() => [] as Subscriber[]),
      ]);
      setTickets(list);
      setSubscribers(subs);
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل التذاكر");
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  async function open(id: number) {
    try {
      setSelected(await api<Ticket>(`/tickets/${id}`));
      setReply("");
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل التذكرة");
    }
  }

  async function create(e: React.FormEvent) {
    e.preventDefault();
    setSaving(true);
    setError("");
    setNotice("");
    try {
      const created = await api<Ticket>("/tickets", {
        method: "POST",
        body: {
          subject,
          body,
          priority,
          subscriber_id: subscriberId ? Number(subscriberId) : null,
        },
      });
      setSubject("");
      setBody("");
      setPriority("normal");
      setSubscriberId("");
      setNotice("تم إنشاء التذكرة");
      await load();
      await open(created.id);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إنشاء التذكرة");
    } finally {
      setSaving(false);
    }
  }

  async function sendReply(e: React.FormEvent) {
    e.preventDefault();
    if (!selected) return;
    setError("");
    try {
      const updated = await api<Ticket>(`/tickets/${selected.id}/messages`, {
        method: "POST",
        body: { body: reply },
      });
      setSelected(updated);
      setReply("");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إرسال الرد");
    }
  }

  async function changeStatus(id: number, status: string) {
    try {
      const updated = await api<Ticket>(`/tickets/${id}`, { method: "PUT", body: { status } });
      if (selected?.id === id) setSelected(updated);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحديث الحالة");
    }
  }

  async function changePriority(id: number, next: string) {
    try {
      const updated = await api<Ticket>(`/tickets/${id}`, { method: "PUT", body: { priority: next } });
      if (selected?.id === id) setSelected(updated);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحديث الأولوية");
    }
  }

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">تذاكر الدعم</h1>
        <p className="mt-1 text-sm text-slate-500">متابعة تذاكر المشتركين والرد عليها وتحديث حالتها</p>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
      {notice && <p className="mb-4 rounded-xl bg-emerald-50 px-4 py-3 text-sm text-emerald-700">{notice}</p>}

      <form onSubmit={create} className="card mb-6 grid gap-4 p-5 sm:grid-cols-2 xl:grid-cols-4">
        <div>
          <label className="label">الموضوع</label>
          <input className="input" value={subject} onChange={(e) => setSubject(e.target.value)} required />
        </div>
        <div>
          <label className="label">المشترك (اختياري)</label>
          <select className="input" value={subscriberId} onChange={(e) => setSubscriberId(e.target.value)}>
            <option value="">بدون مشترك</option>
            {subscribers.map((s) => (
              <option key={s.id} value={s.id}>
                {s.username}
              </option>
            ))}
          </select>
        </div>
        <div>
          <label className="label">الأولوية</label>
          <select className="input" value={priority} onChange={(e) => setPriority(e.target.value)}>
            <option value="low">منخفضة</option>
            <option value="normal">عادية</option>
            <option value="high">عالية</option>
          </select>
        </div>
        <div>
          <label className="label">الرسالة الأولى</label>
          <input className="input" value={body} onChange={(e) => setBody(e.target.value)} />
        </div>
        <div className="sm:col-span-2 xl:col-span-4">
          <button className="btn-primary" disabled={saving}>
            {saving ? "جارٍ الحفظ..." : "فتح تذكرة"}
          </button>
        </div>
      </form>

      <div className="grid gap-6 xl:grid-cols-3">
        <div className="card overflow-hidden xl:col-span-2">
          <div className="overflow-x-auto">
            <table className="table-base">
              <thead>
                <tr>
                  <th>#</th>
                  <th>الموضوع</th>
                  <th>المشترك</th>
                  <th>الأولوية</th>
                  <th>الرسائل</th>
                  <th>الحالة</th>
                  <th>إجراء</th>
                </tr>
              </thead>
              <tbody>
                {tickets.length === 0 && (
                  <tr>
                    <td colSpan={7} className="py-10 text-center text-slate-400">
                      لا توجد تذاكر
                    </td>
                  </tr>
                )}
                {tickets.map((t) => (
                  <tr key={t.id} className={selected?.id === t.id ? "bg-brand-50/40" : undefined}>
                    <td className="text-slate-400">{t.id}</td>
                    <td className="font-semibold text-slate-800">{t.subject}</td>
                    <td className="text-slate-600" dir="ltr">
                      {t.subscriber_username || "—"}
                    </td>
                    <td>
                      <span className={t.priority === "high" ? "badge-red" : t.priority === "low" ? "badge-slate" : "badge-amber"}>
                        {priorityLabels[t.priority] ?? t.priority}
                      </span>
                    </td>
                    <td>{t.message_count}</td>
                    <td>
                      <span className={t.status === "closed" ? "badge-slate" : t.status === "answered" ? "badge-amber" : "badge-green"}>
                        {statusLabels[t.status] ?? t.status}
                      </span>
                    </td>
                    <td>
                      <button className="btn-ghost btn-sm" onClick={() => open(t.id)}>
                        عرض
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>

        {selected && (
          <div className="card flex flex-col p-5">
            <div className="mb-3 flex items-start justify-between gap-2">
              <div>
                <h2 className="text-lg font-bold text-slate-900">{selected.subject}</h2>
                <div className="text-xs text-slate-500">
                  {selected.subscriber_username ? `المشترك: ${selected.subscriber_username}` : "بدون مشترك"}
                </div>
              </div>
              <button className="btn-ghost btn-sm" onClick={() => setSelected(null)}>
                إغلاق
              </button>
            </div>

            <div className="mb-4 grid grid-cols-2 gap-3">
              <div>
                <label className="label">الحالة</label>
                <select className="input" value={selected.status} onChange={(e) => changeStatus(selected.id, e.target.value)}>
                  <option value="open">مفتوحة</option>
                  <option value="answered">تم الرد</option>
                  <option value="closed">مغلقة</option>
                </select>
              </div>
              <div>
                <label className="label">الأولوية</label>
                <select className="input" value={selected.priority} onChange={(e) => changePriority(selected.id, e.target.value)}>
                  <option value="low">منخفضة</option>
                  <option value="normal">عادية</option>
                  <option value="high">عالية</option>
                </select>
              </div>
            </div>

            <div className="mb-4 flex-1 space-y-2 overflow-y-auto">
              {(selected.messages ?? []).length === 0 && (
                <p className="text-sm text-slate-400">لا توجد رسائل.</p>
              )}
              {(selected.messages ?? []).map((m) => (
                <div
                  key={m.id}
                  className={`rounded-xl px-3 py-2 text-sm ${
                    m.sender === "staff" ? "bg-brand-50 text-slate-800" : "bg-slate-100 text-slate-700"
                  }`}
                >
                  <div className="mb-1 flex items-center justify-between text-[11px] text-slate-400">
                    <span>{m.staff_username || (m.sender === "staff" ? "الطاقم" : "المشترك")}</span>
                    <span dir="ltr">{new Date(m.created_at).toLocaleString("ar")}</span>
                  </div>
                  <div className="whitespace-pre-wrap">{m.body}</div>
                </div>
              ))}
            </div>

            <form onSubmit={sendReply} className="space-y-2 border-t border-slate-200 pt-3">
              <textarea
                className="input min-h-[70px]"
                value={reply}
                onChange={(e) => setReply(e.target.value)}
                placeholder="اكتب الرد..."
                required
              />
              <button className="btn-primary btn-sm w-full">إرسال الرد</button>
            </form>
          </div>
        )}
      </div>
    </div>
  );
}
