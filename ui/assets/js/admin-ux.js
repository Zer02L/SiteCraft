(() => {
	const ACCENT =
		"px-3 py-1.5 rounded-lg bg-admin-accent hover:bg-admin-accent-hover text-admin-on-accent text-xs font-semibold cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-admin-border-focus";
	const DANGER =
		"px-3 py-1.5 rounded-lg bg-admin-danger-muted hover:opacity-90 text-admin-danger border border-admin-danger-border text-xs font-semibold cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-admin-border-focus";

	const toast = (message, tone) => {
		window.dispatchEvent(
			new CustomEvent("admin-toast", { detail: { message, tone } }),
		);
	};

	function askConfirm(message, options = {}) {
		const { danger = false, okLabel = "Подтвердить" } = options;
		const dlg = document.getElementById("admin-confirm-dialog");
		if (!dlg) {
			return Promise.resolve(window.confirm(message));
		}
		const msgEl = dlg.querySelector("[data-confirm-message]");
		if (msgEl) {
			msgEl.textContent = message;
		}
		const ok = dlg.querySelector("[data-confirm-ok]");
		if (ok) {
			ok.textContent = okLabel;
			ok.className = danger ? DANGER : ACCENT;
		}
		dlg.returnValue = "";
		return new Promise((resolve) => {
			dlg.addEventListener(
				"close",
				() => resolve(dlg.returnValue === "ok"),
				{ once: true },
			);
			dlg.showModal();
		});
	}

	// 1) hx-confirm -> собственный <dialog>
	document.addEventListener("htmx:confirm", (e) => {
		const { ctx, issueRequest, dropRequest } = e.detail || {};
		if (!ctx?.confirm) return;
		e.preventDefault();
		const action = ctx.request?.action || "";
		const danger =
			ctx.request?.method === "DELETE" ||
			/delete|permanent|trash/.test(action) ||
			/удал|очист|безвозврат/i.test(ctx.confirm);
		askConfirm(ctx.confirm, {
			danger,
			okLabel: danger ? "Удалить" : "Подтвердить",
		}).then((yes) => (yes ? issueRequest() : dropRequest()));
	});

	// 2) Мост для тостов.
	// shortcut: htmx 4 игнорирует HX-Trigger-After-Settle, а Fetch декодирует заголовок как Latin-1; убрать, когда сервер перейдёт на HX-Trigger с ASCII-экранированным JSON.
	const headerJSON = (headers, name) => {
		const raw = headers?.get?.(name);
		if (!raw) return null;
		try {
			const bytes = Uint8Array.from(raw, (c) => c.charCodeAt(0));
			return JSON.parse(new TextDecoder().decode(bytes));
		} catch {
			return null;
		}
	};

	document.addEventListener("htmx:after:request", (e) => {
		const ctx = e.detail?.ctx;
		if (!ctx?.response) return;
		const payload = headerJSON(
			ctx.response.headers,
			"HX-Trigger-After-Settle",
		)?.["admin-toast"];
		if (payload?.message) {
			toast(payload.message, payload.tone);
		} else if (ctx.response.status >= 400 && ctx.request?.method !== "GET") {
			toast("Не удалось выполнить действие. Попробуйте ещё раз.", "error");
		}
		if (
			ctx.response.status < 400 &&
			e.target?.matches?.("form[data-dirty-guard]")
		) {
			delete e.target.dataset.dirty;
		}
	});

	document.addEventListener("htmx:error", (e) => {
		const ctx = e.detail?.ctx;
		if (ctx?.request && ctx.request.method !== "GET") {
			toast("Нет связи с сервером. Изменения не сохранены.", "error");
		}
	});

	// 3) Защита несохранённых форм
	const markDirty = (e) => {
		const form = e.target?.closest?.("form[data-dirty-guard]");
		if (form) form.dataset.dirty = "1";
	};
	document.addEventListener("input", markDirty);
	document.addEventListener("change", markDirty);

	const dirtyForm = () =>
		document.querySelector("#admin-tab-content form[data-dirty-guard][data-dirty]");

	window.addEventListener("beforeunload", (e) => {
		if (dirtyForm()) {
			e.preventDefault();
			e.returnValue = "";
		}
	});

	// 4) Общий индикатор загрузки + подтверждение ухода с несохранённой формы
	let pending = 0;
	const syncBar = () => {
		document
			.getElementById("admin-htmx-indicator")
			?.classList.toggle("is-loading", pending > 0);
	};

	document.addEventListener("htmx:before:request", (e) => {
		const ctx = e.detail?.ctx;
		const src = e.target;
		const form = dirtyForm();
		if (
			form &&
			ctx?.request?.method === "GET" &&
			ctx.target?.id === "admin-tab-content" &&
			!form.contains(src)
		) {
			e.preventDefault();
			askConfirm("Есть несохранённые изменения. Уйти без сохранения?", {
				danger: true,
				okLabel: "Уйти без сохранения",
			}).then((yes) => {
				if (!yes) {
					window.dispatchEvent(new CustomEvent("admin-nav-cancelled"));
					return;
				}
				delete form.dataset.dirty;
				if (
					src instanceof HTMLElement &&
					src !== ctx.target &&
					src !== document.body
				) {
					src.click();
				} else {
					htmx.ajax("GET", ctx.request.action, {
						target: "#admin-tab-content",
						swap: "innerHTML transition:true",
						push: ctx.push,
					});
				}
			});
			return;
		}
		if (ctx) {
			ctx._uxCounted = true;
			pending += 1;
			syncBar();
		}
	});

	document.addEventListener("htmx:finally:request", (e) => {
		if (!e.detail?.ctx?._uxCounted) return;
		pending = Math.max(0, pending - 1);
		syncBar();
	});
})();
