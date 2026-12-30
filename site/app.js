/* docyard static site — progressive enhancements with standards fallbacks */

// 1. Conditional Popover API polyfill (load ONLY when missing)
if (!Object.hasOwn(HTMLElement.prototype, "popover")) {
  import("https://unpkg.com/@oddbird/popover-polyfill@latest/dist/popover.min.js").catch(() => {});
}

// 2. Conditional focusgroup polyfill (load ONLY when missing)
if (!Object.hasOwn(HTMLElement.prototype, "focusGroup")) {
  import("https://esm.sh/@microsoft/focusgroup-polyfill")
    .then((m) => {
      if (typeof m.polyfill === "function") m.polyfill();
    })
    .catch(() => {});
}

// 3. Two-state color-scheme toggle (matches modern-web-guidance dark-mode-toggle)
(() => {
  const meta = document.querySelector('meta[name="color-scheme"]');
  const btn = document.getElementById("theme-toggle");
  if (!meta || !btn) return;

  const mq = window.matchMedia("(prefers-color-scheme: dark)");

  const getRenderedScheme = () => {
    if (meta.content === "dark" || meta.content === "light") return meta.content;
    return mq.matches ? "dark" : "light";
  };

  btn.addEventListener("click", () => {
    const target = getRenderedScheme() === "dark" ? "light" : "dark";
    const osScheme = mq.matches ? "dark" : "light";
    // Only check divergence at storage time — never retroactively clear on matchMedia change
    try {
      if (target === osScheme) {
        localStorage.removeItem("color-scheme");
        meta.content = "light dark";
      } else {
        localStorage.setItem("color-scheme", target);
        meta.content = target;
      }
    } catch (_) {
      meta.content = target === osScheme ? "light dark" : target;
    }
  });

  window.addEventListener("storage", (e) => {
    if (e.key === "color-scheme") {
      meta.content = e.newValue ?? "light dark";
    }
  });
})();

// 4. Responsive Navbar (ResizeObserver measurement + setAttribute/removeAttribute)
(() => {
  const header = document.querySelector(".site-header");
  const inner = header?.querySelector(".header-inner");
  const menu = document.getElementById("site-menu");
  if (!header || !inner || !menu) return;

  let lastHeaderWidth = 0;

  const updateNavLayout = (force = false) => {
    const headerWidth = header.getBoundingClientRect().width;
    const isCurrentlyWide = header.classList.contains("is-wide");

    // While collapsed, only remeasure when width grows (prevents thrashing)
    if (!force && !isCurrentlyWide && headerWidth <= lastHeaderWidth) {
      lastHeaderWidth = headerWidth;
      return;
    }
    lastHeaderWidth = headerWidth;

    const wasOpen = !isCurrentlyWide && menu.matches?.(":popover-open");
    header.classList.add("is-measuring");
    header.classList.add("is-wide");
    menu.removeAttribute("popover");

    const fitsInline = inner.scrollWidth <= inner.clientWidth + 1;

    if (!fitsInline) {
      header.classList.remove("is-wide");
      menu.setAttribute("popover", "auto");
      if (wasOpen && typeof menu.showPopover === "function") {
        try { menu.showPopover(); } catch (_) {}
      }
    }

    requestAnimationFrame(() => {
      header.classList.remove("is-measuring");
    });
  };

  const ro = new ResizeObserver(() => updateNavLayout(false));
  ro.observe(header);
  ro.observe(menu);
  if (document.fonts?.ready) {
    document.fonts.ready.then(() => updateNavLayout(true));
  }
  updateNavLayout(true);
})();

// 5. Accessible Tabs (selection follows focus, focusgroupstart, hidden="until-found", beforematch)
(() => {
  document.querySelectorAll(".tabs").forEach((root) => {
    const tablist = root.querySelector('[focusgroup^="tablist"]');
    if (!tablist) return;
    const tabs = Array.from(tablist.querySelectorAll("button"));
    const panels = Array.from(root.querySelectorAll('[role="tabpanel"]'));

    const selectTab = (selected, moveFocus = false) => {
      tabs.forEach((tab) => {
        const active = tab === selected;
        tab.setAttribute("aria-selected", String(active));
        tab.toggleAttribute("focusgroupstart", active);
        if (!Object.hasOwn(HTMLElement.prototype, "focusGroup")) {
          tab.tabIndex = active ? 0 : -1;
        }
      });

      panels.forEach((panel) => {
        const match = panel.getAttribute("aria-labelledby") === selected.id;
        if (match) {
          panel.removeAttribute("hidden");
          panel.setAttribute("tabindex", "0");
        } else {
          panel.hidden = "until-found";
          panel.removeAttribute("tabindex");
        }
      });

      selected.scrollIntoView({ block: "nearest", inline: "nearest", container: "nearest" });
      if (moveFocus) selected.focus();
    };

    tabs.forEach((tab, idx) => {
      tab.addEventListener("click", () => selectTab(tab));
      tab.addEventListener("focus", () => selectTab(tab));
      tab.addEventListener("keydown", (e) => {
        if (Object.hasOwn(HTMLElement.prototype, "focusGroup")) return;
        let next = null;
        if (e.key === "ArrowRight") next = tabs[(idx + 1) % tabs.length];
        else if (e.key === "ArrowLeft") next = tabs[(idx - 1 + tabs.length) % tabs.length];
        else if (e.key === "Home") next = tabs[0];
        else if (e.key === "End") next = tabs[tabs.length - 1];
        if (next) {
          e.preventDefault();
          selectTab(next, true);
        }
      });
    });

    // Find-in-page sync for hidden="until-found"
    panels.forEach((panel) => {
      panel.addEventListener("beforematch", () => {
        const tabId = panel.getAttribute("aria-labelledby");
        const tab = tabs.find((t) => t.id === tabId);
        if (tab) selectTab(tab);
      });
    });

    // Edge-fade fallback for browsers without scroll-driven animations
    if (!CSS.supports("animation-timeline", "scroll()") && tabs.length >= 2) {
      const first = tabs[0];
      const last = tabs[tabs.length - 1];
      const io = new IntersectionObserver(
        (entries) => {
          for (const { target, intersectionRatio } of entries) {
            tablist.classList.toggle(
              target === first ? "more-start" : "more-end",
              intersectionRatio < 1
            );
          }
        },
        { root: tablist, threshold: 1, rootMargin: "1px" }
      );
      io.observe(first);
      io.observe(last);
    }
  });
})();

// 6. Interactive Architecture / Data-Flow Visualizer (index.html)
(() => {
  const buttons = Array.from(document.querySelectorAll(".flow-stage-btn"));
  const detailTitle = document.getElementById("flow-detail-title");
  const detailDesc = document.getElementById("flow-detail-desc");
  const detailKV = document.getElementById("flow-detail-kv");
  const detailCodeLabel = document.getElementById("flow-code-label");
  const detailCode = document.getElementById("flow-code");
  if (!buttons.length || !detailTitle || !detailDesc || !detailKV || !detailCodeLabel || !detailCode) return;

  const STAGES = {
    ingest: {
      title: "1. Git Commit & Transactional Outbox",
      desc: "Studio edits commit directly to a bare Git repository per project. In the same PostgreSQL transaction, Docyard inserts a deployment record and queues a build_deployment job in outbox_jobs.",
      kv: [
        ["Storage", "data/repos/orgs/<org>/projects/<id>.git"],
        ["API Route", "POST /v1/projects/{project_id}/editor/commit"],
        ["Queue", "FOR UPDATE SKIP LOCKED (750 ms poll)"],
        ["Auth", "Argon2id session + X-CSRF-Token or dy_live_ Bearer key"],
      ],
      label: "internal/jobs/worker.go",
      code: `SELECT id, organization_id, job_type, payload
FROM outbox_jobs
WHERE status = 'pending' AND run_after <= now()
ORDER BY created_at ASC
FOR UPDATE SKIP LOCKED
LIMIT 1;`,
    },
    build: {
      title: "2. Sandboxed Rust Compiler (docyard-builder)",
      desc: "The Go worker checks out the exact commit SHA via git archive and invokes docyard-builder with a stripped environment (minimal PATH, HOME=/nonexistent, no inherited secrets or database URLs).",
      kv: [
        ["MDX / HTML", "pulldown-cmark 0.12 + ammonia 4.0 sanitizer"],
        ["OpenAPI", "3.0 / 3.1 $ref resolver with cycle detection"],
        ["Timeout", "DOCYARD_BUILD_TIMEOUT_SECONDS (default 60s)"],
        ["Outputs", "Static HTML, sitemap.xml, llms.txt, search_chunks.json"],
      ],
      label: "internal/builder/runner.go",
      code: `cmd := exec.CommandContext(runCtx, r.binPath,
  "build", "--input", inputDir,
  "--output", outputDir, "--site-url", siteURL,
)
cmd.Env = []string{
  "PATH=" + os.Getenv("PATH"),
  "HOME=/nonexistent",
}`,
    },
    publish: {
      title: "3. Immutable Artifacts & Atomic Version Pointer",
      desc: "Each build writes to its own deployment prefix without overwriting prior releases. Once uploaded, Docyard inserts OpenAPI summaries and RLS-scoped search chunks, then atomically flips active_deployment_id.",
      kv: [
        ["Prefix", "orgs/<org>/projects/<id>/deployments/<dep_id>"],
        ["Isolation", "ENABLE / FORCE ROW LEVEL SECURITY (app.current_org_id)"],
        ["Search", "PostgreSQL tsvector + pg_trgm via /_docyard/search"],
        ["Rollback", "POST /v1/projects/{id}/versions/{ver}/rollback"],
      ],
      label: "internal/deployments/service.go",
      code: `UPDATE project_versions
SET active_deployment_id = $2
WHERE id = $1 AND project_id = $3;

-- Prior immutable artifacts stay intact for 1-click rollback
-- or GET /v1/deployments/{id}/offline-bundle (.zip)`,
    },
    deliver: {
      title: "4. Delivery, Custom Domains & On-Demand TLS",
      desc: "Published bundles are served under /docs/{slug}/ or any verified custom hostname with strict Content-Security-Policy (SHA-256 pinned FOUC script) and Caddy-compatible on-demand TLS checks.",
      kv: [
        ["Docs Route", "GET /docs/{project_slug}/v/{version_slug}/*"],
        ["TLS Check", "GET /_docyard/tls/check?domain=docs.acme.com"],
        ["Visibility", "public · password (HMAC cookie) · authenticated"],
        ["AI Agents", "/docs/{slug}/llms.txt & llms-full.txt"],
      ],
      label: "internal/httpapi/handlers_docs.go",
      code: `Content-Security-Policy:
  default-src 'self';
  script-src 'self' 'sha256-<foucScriptSHA256>';
  style-src 'self';
  object-src 'none'; frame-ancestors 'none'`,
    },
  };

  const renderStage = (key) => {
    const s = STAGES[key];
    if (!s) return;
    buttons.forEach((b) => b.setAttribute("aria-pressed", String(b.dataset.stage === key)));
    detailTitle.textContent = s.title;
    detailDesc.textContent = s.desc;
    detailKV.innerHTML = "";
    s.kv.forEach(([k, v]) => {
      const dt = document.createElement("dt");
      dt.textContent = k;
      const dd = document.createElement("dd");
      dd.textContent = v;
      detailKV.append(dt, dd);
    });
    detailCodeLabel.textContent = s.label;
    detailCode.textContent = s.code;
  };

  buttons.forEach((btn) => {
    btn.addEventListener("click", () => renderStage(btn.dataset.stage));
  });
})();

// 7. Copy Buttons for Code Blocks
(() => {
  document.querySelectorAll(".copy-btn").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const surface = btn.closest(".code-surface");
      const code = surface?.querySelector("pre code")?.textContent ?? "";
      if (!code) return;
      try {
        await navigator.clipboard.writeText(code);
        const orig = btn.textContent;
        btn.textContent = "Copied";
        setTimeout(() => { btn.textContent = orig; }, 1400);
      } catch (_) {
        btn.textContent = "Failed";
        setTimeout(() => { btn.textContent = "Copy"; }, 1400);
      }
    });
  });
})();

// 8. Docs Scrollspy (scroll-target-group + IntersectionObserver fallback)
(() => {
  const toc = document.querySelector(".docs-toc");
  if (!toc) return;
  const links = Array.from(toc.querySelectorAll('a[href^="#"]'));
  const sections = Array.from(document.querySelectorAll(".docs-article section[id]"));
  if (!links.length || !sections.length) return;

  if (CSS.supports("scroll-target-group: auto")) {
    const syncAriaCurrent = () => {
      const currentLink = toc.querySelector("a:target-current");
      links.forEach((link) => {
        link.setAttribute("aria-current", link === currentLink ? "true" : "false");
      });
    };
    syncAriaCurrent();
    document.addEventListener("scrollend", syncAriaCurrent);
  } else {
    const io = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.isIntersecting) {
            const id = entry.target.getAttribute("id");
            links.forEach((link) => {
              const isActive = link.getAttribute("href") === `#${id}`;
              link.classList.toggle("target-current", isActive);
              link.setAttribute("aria-current", String(isActive));
            });
          }
        }
      },
      { rootMargin: "-25% 0px -65% 0px", threshold: 0 }
    );
    sections.forEach((sec) => io.observe(sec));
  }
})();

// 9. Docs Scroll Progress Indicator fallback
(() => {
  const bar = document.getElementById("progress");
  if (!bar) return;
  if (!CSS.supports("animation-timeline", "scroll()")) {
    const update = () => {
      const scrollable = document.documentElement.scrollHeight - window.innerHeight;
      const pct = scrollable > 0 ? Math.min(1, Math.max(0, window.scrollY / scrollable)) : 0;
      bar.style.transform = `scaleX(${pct})`;
    };
    window.addEventListener("scroll", update, { passive: true });
    update();
  }
})();
