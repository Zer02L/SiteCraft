/**
 * SiteCraft Admin Blocks Editor
 * Interactive Visual Builder, Live Preview, and OKLCH Design Token Tuner
 * (Requires admin-oklch-guard.js and admin-palette-extractor.js)
 */

// 1. Helper to open block editor modal from external contexts
window.openBlockEditor = function(id, title, content, bType, variant) {
	var idInp = document.getElementById('edit-block-id');
	if (idInp) idInp.value = id;
	var typeInp = document.getElementById('edit-block-type');
	if (typeInp) typeInp.value = bType;
	var titleInp = document.getElementById('edit-block-title');
	if (titleInp) titleInp.value = title;
	var contentInp = document.getElementById('edit-block-content');
	if (contentInp) contentInp.value = content;
	var variantRow = document.getElementById('edit-variant-row');
	var variantSelect = document.getElementById('edit-block-variant');
	if (variantRow && variantSelect) {
		if (bType === 'hero') {
			variantRow.style.display = 'block';
			variantSelect.value = variant || 'classic';
		} else {
			variantRow.style.display = 'none';
		}
	}
	const dlg = document.getElementById('edit-block-dialog');
	if (dlg) {
		const root = dlg.closest('[x-data]');
		if (root && window.Alpine) {
			try {
				const d = Alpine.$data(root);
				if (d) {
					d.editBlock = { id: id, title: title, content: content, type: bType, variant: variant || 'classic' };
				}
			} catch (e) {}
		}
		dlg.showModal();
	}
};

function getCsrfHeaders() {
	var meta = document.querySelector('meta[name="csrf-token"]');
	return (meta && meta.content) ? { 'X-CSRF-Token': meta.content } : {};
}

function getBlockOrder(list) {
	if (!list) return [];
	return Array.from(list.querySelectorAll('[data-block-item]'))
		.map(function(el) { return el.getAttribute('data-block-id'); })
		.filter(Boolean);
}

function refreshBlockIndices(list, draggedCard, ghost) {
	if (!list) return;
	var cards = Array.from(list.querySelectorAll('[data-block-item]'));
	cards.forEach(function(item, idx) {
		const num = String(idx + 1);
		const badge = item.querySelector('[data-block-index]');
		if (badge) badge.textContent = num;
		if (ghost && item === draggedCard) {
			const ghostBadge = ghost.querySelector('[data-block-index]');
			if (ghostBadge) ghostBadge.textContent = num;
		}
	});
}

function createDragGhost(card, rect) {
	var ghost = card.cloneNode(true);
	// Mark x-ignore before appending to body so Alpine does not initialize the detached clone out of scope.
	ghost._x_ignore = true;
	ghost.setAttribute('x-ignore', '');
	ghost.removeAttribute('id');
	ghost.removeAttribute('data-block-item');
	ghost.removeAttribute('data-block-id');
	ghost.removeAttribute('data-dragging-placeholder');
	ghost.setAttribute('aria-hidden', 'true');
	ghost.querySelectorAll('[popover]').forEach(function(el) { el.remove(); });
	ghost.querySelectorAll('[id]').forEach(function(el) { el.removeAttribute('id'); });
	ghost.querySelectorAll('[style]').forEach(function(el) {
		if (el.style) {
			el.style.removeProperty('anchor-name');
			el.style.removeProperty('position-anchor');
		}
	});
	ghost.style.position = 'fixed';
	ghost.style.left = rect.left + 'px';
	ghost.style.top = rect.top + 'px';
	ghost.style.width = rect.width + 'px';
	ghost.style.margin = '0';
	ghost.classList.add('admin-block-drag-ghost');
	document.body.appendChild(ghost);
	return ghost;
}

function updateDropSlot(state, clientY) {
	if (!state || !state.list || !state.card) return;
	var cards = Array.from(state.list.querySelectorAll('[data-block-item]'));
	var draggedIdx = cards.indexOf(state.card);
	if (draggedIdx === -1) return;

	for (let i = 0; i < draggedIdx; i++) {
		const rectUp = cards[i].getBoundingClientRect();
		if (clientY < rectUp.top + rectUp.height / 2) {
			state.list.insertBefore(state.card, cards[i]);
			refreshBlockIndices(state.list, state.card, state.ghost);
			return;
		}
	}
	for (let j = cards.length - 1; j > draggedIdx; j--) {
		const rectDown = cards[j].getBoundingClientRect();
		if (clientY > rectDown.top + rectDown.height / 2) {
			state.list.insertBefore(state.card, cards[j].nextSibling);
			refreshBlockIndices(state.list, state.card, state.ghost);
			return;
		}
	}
}

function startAutoScroll(state) {
	var edge = 48;
	var maxStep = 14;
	function step() {
		if (!state.active) return;
		const sc = state.scrollArea;
		let scrolled = false;
		if (sc && sc.scrollHeight > sc.clientHeight + 1) {
			const r = sc.getBoundingClientRect();
			if (state.lastY < r.top + edge && sc.scrollTop > 0) {
				const ratioUp = Math.min(1, (r.top + edge - state.lastY) / edge);
				sc.scrollTop -= Math.max(2, Math.round(maxStep * ratioUp));
				scrolled = true;
			} else if (state.lastY > r.bottom - edge && sc.scrollTop + sc.clientHeight < sc.scrollHeight) {
				const ratioDown = Math.min(1, (state.lastY - (r.bottom - edge)) / edge);
				sc.scrollTop += Math.max(2, Math.round(maxStep * ratioDown));
				scrolled = true;
			}
		} else {
			const vh = window.innerHeight || document.documentElement.clientHeight;
			if (state.lastY < edge && window.scrollY > 0) {
				const wUp = Math.min(1, (edge - state.lastY) / edge);
				window.scrollBy(0, -Math.max(2, Math.round(maxStep * wUp)));
				scrolled = true;
			} else if (state.lastY > vh - edge) {
				const wDown = Math.min(1, (state.lastY - (vh - edge)) / edge);
				window.scrollBy(0, Math.max(2, Math.round(maxStep * wDown)));
				scrolled = true;
			}
		}
		if (scrolled) {
			updateDropSlot(state, state.lastY);
		}
		state.rafId = window.requestAnimationFrame(step);
	}
	state.rafId = window.requestAnimationFrame(step);
}

// 3. Alpine.data component registration
(function() {
	function registerBlocksEditor() {
		if (!window.Alpine || window._adminBlocksEditorRegistered) return;
		window._adminBlocksEditorRegistered = true;

		Alpine.data('adminBlocksEditor', function(config) {
			config = config || {};
			var theme = config.theme || 'main';
			var primary = config.primary || '#1e293b';
			var accent = config.accent || '#2563eb';
			var surface = config.surface || '#ffffff';
			var flavor = config.flavor || 'corporate';
			var font = config.font || 'inter';

			return {
				activeSubTab: 'blocks',
				canvasDevice: 'desktop',
				containerWidth: 900,
				selectedBlockId: '',
				responsiveView: 'both',
				_dragState: null,
				_reorderSeq: 0,
				_boundPointerDown: null,
				_boundMessage: null,
				_boundPaste: null,
				editBlock: {
					id: '',
					title: '',
					content: '',
					type: '',
					variant: ''
				},
				themePreset: theme,
				flavorPreset: flavor,
				fontPreset: font,
				tokens: {
					primary: primary,
					accent: accent,
					surface: surface,
					radiusBtn: '8px',
					radiusCard: '24px'
				},
				contrastRatio: 7.2,
				contrastPass: true,
				activeTuner: '',
				inspectRole: 'primary',
				brandHue: 220,
				brandChroma: 0.16,
				brandLightness: 35,
				lightnessGradient: '',
				safeZones: {
					isLightBg: true,
					aaPercent: 55,
					aaaPercent: 40
				},
				radarStatus: {
					checked: false,
					hasOverflow: false,
					diff: 0,
					culprits: []
				},
				saveStatus: '',
				seedColor: accent,
				isGrayscale: false,
				harmonyPreset: 'brand',
				neutralTemp: 'brand',
				accentScale: [],
				copiedStep: '',
				showProTools: false,
				presetSwatches: {
					primary: [
						{ name: 'Slate', hex: '#0f172a' },
						{ name: 'Midnight', hex: '#09090b' },
						{ name: 'Navy', hex: '#0f1e36' },
						{ name: 'Emerald', hex: '#06231a' },
						{ name: 'Burgundy', hex: '#2c0d16' },
						{ name: 'Espresso', hex: '#231610' },
						{ name: 'Zinc', hex: '#18181b' },
						{ name: 'Indigo', hex: '#1e1b4b' }
					],
					accent: [
						{ name: 'Amber', hex: '#d97706' },
						{ name: 'Blue', hex: '#2563eb' },
						{ name: 'Emerald', hex: '#059669' },
						{ name: 'Crimson', hex: '#dc2626' },
						{ name: 'Indigo', hex: '#4f46e5' },
						{ name: 'Rose', hex: '#e11d48' },
						{ name: 'Cyan', hex: '#0891b2' },
						{ name: 'Dark', hex: '#0f172a' }
					],
					surface: [
						{ name: 'White', hex: '#ffffff' },
						{ name: 'Parchment', hex: '#faf8f5' },
						{ name: 'Ice Slate', hex: '#f8fafc' },
						{ name: 'Neutral', hex: '#f9fafb' },
						{ name: 'Night', hex: '#0b0f19' },
						{ name: 'Dark Zinc', hex: '#18181b' }
					]
				},
				imageExtractor: {
					isOpen: false,
					isProcessing: false,
					isDragOver: false,
					imageSrc: '',
					fileName: '',
					dominantColors: [],
					curatedPalettes: [],
					selectedPaletteId: '',
					sampleRole: 'accent',
					pickedPixelHex: '',
					statusMsg: '',
					errorMsg: ''
				},
				init() {
					this.$nextTick(() => { this.updateContainerWidth(); });
					if ('ResizeObserver' in window && this.$el) {
						this._resizeObserver = new ResizeObserver(() => { this.updateContainerWidth(); });
						this._resizeObserver.observe(this.$el);
					}
					if (this.$el) {
						this._boundPointerDown = (e) => this.onBlockPointerDown(e);
						this.$el.addEventListener('pointerdown', this._boundPointerDown);
					}
					this._boundMessage = (e) => {
						if (e.origin !== window.location.origin) return;
						if (e.data && e.data.type === 'PREVIEW_BLOCK_CLICKED') {
							if (e.data.blockId) {
								this.selectBlock(e.data.blockId, e.data.blockType, false);
							}
						}
						if (e.data && e.data.type === 'SITE_OVERFLOW_REPORT') {
							this.radarStatus = {
								checked: true,
								hasOverflow: !!e.data.hasOverflow,
								diff: e.data.diff || 0,
								culprits: e.data.culprits || []
							};
						}
					};
					window.addEventListener('message', this._boundMessage);
					this._boundPaste = (e) => {
						if (!this.imageExtractor.isOpen) return;
						if (e.clipboardData && e.clipboardData.items) {
							for (let i = 0; i < e.clipboardData.items.length; i++) {
								const item = e.clipboardData.items[i];
								if (item.type.indexOf('image') !== -1) {
									const file = item.getAsFile();
									if (file) {
										this.handleImageFile(file);
										break;
									}
								}
							}
						}
					};
					window.addEventListener('paste', this._boundPaste);
					this.$nextTick(() => {
						this.syncFromHex(this.tokens[this.inspectRole] || this.tokens.primary);
						this.updateScale();
					});
				},
				updateContainerWidth() {
					const el = this.$refs.canvasContainer;
					if (el) {
						this.containerWidth = el.clientWidth || 800;
					}
				},
				get scaleFactor() {
					if (this.canvasDevice === 'desktop') {
						const targetWidth = 1280;
						const available = Math.max(300, (this.containerWidth || 800) - 8);
						return Math.min(1, Math.max(0.2, available / targetWidth));
					}
					return 1;
				},
				setDevice(dev) {
					this.canvasDevice = dev;
					this.$nextTick(() => {
						this.updateContainerWidth();
						setTimeout(() => { this.triggerRadarCheck(); }, 350);
					});
				},
				triggerRadarCheck() {
					const frame = document.getElementById('preview-canvas');
					if (frame && frame.contentWindow) {
						frame.contentWindow.postMessage({ type: 'SITE_CHECK_OVERFLOW' }, window.location.origin);
					}
				},
				selectBlock(id, bType, scrollIframe = true) {
					this.selectedBlockId = id;
					const card = document.getElementById('block-card-' + id);
					if (card) {
						card.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
					}
					if (scrollIframe) {
						const frame = document.getElementById('preview-canvas');
						if (frame && frame.contentWindow) {
							frame.contentWindow.postMessage({
								type: 'SITE_SCROLL_TO_BLOCK',
								blockId: id,
								blockType: bType
							}, window.location.origin);
						}
					}
				},
				openEdit(id, title, content, bType, variant) {
					this.editBlock = {
						id: id,
						title: title,
						content: content,
						type: bType,
						variant: variant
					};
					const dlg = document.getElementById('edit-block-dialog');
					if (dlg) dlg.showModal();
				},
				sendTokenUpdate(key, val) {
					const frame = document.getElementById('preview-canvas');
					if (frame && frame.contentWindow) {
						frame.contentWindow.postMessage({ type: 'SITE_TOKEN_UPDATE', key: key, value: val }, window.location.origin);
					}
					if (key === '--color-accent') {
						this.updateScale();
					}
					this.syncFromHex(this.tokens[this.inspectRole]);
				},
				sendThemeUpdate(newTheme) {
					this.themePreset = newTheme;
					const frame = document.getElementById('preview-canvas');
					if (frame && frame.contentWindow) {
						frame.contentWindow.postMessage({ type: 'SITE_THEME_UPDATE', theme: newTheme }, window.location.origin);
					}
				},
				applyPresetStyle(preset) {
					if (!preset) return;
					this.themePreset = preset.theme;
					this.flavorPreset = preset.flavor;
					this.fontPreset = preset.font;
					this.tokens.primary = preset.primary;
					this.tokens.accent = preset.accent;
					this.tokens.surface = preset.surface;

					const frame = document.getElementById('preview-canvas');
					if (frame && frame.contentWindow) {
						frame.contentWindow.postMessage({ type: 'SITE_THEME_UPDATE', theme: preset.theme }, window.location.origin);
						frame.contentWindow.postMessage({ type: 'SITE_FLAVOR_UPDATE', flavor: preset.flavor }, window.location.origin);
						frame.contentWindow.postMessage({ type: 'SITE_FONT_UPDATE', font: preset.font }, window.location.origin);
						frame.contentWindow.postMessage({ type: 'SITE_TOKEN_UPDATE', key: '--color-primary', value: preset.primary }, window.location.origin);
						frame.contentWindow.postMessage({ type: 'SITE_TOKEN_UPDATE', key: '--color-accent', value: preset.accent }, window.location.origin);
						frame.contentWindow.postMessage({ type: 'SITE_TOKEN_UPDATE', key: '--color-surface', value: preset.surface }, window.location.origin);
					}
					this.updateScale();
					this.syncFromHex(this.tokens[this.inspectRole]);

					// Persist immediately in 1 click
					var fd = new FormData();
					fd.append('preset_id', preset.id);
					this.saveStatus = 'Применение стиля...';
					fetch('/admin/api/theme/apply', { method: 'POST', headers: getCsrfHeaders(), body: fd })
						.then(r => r.text())
						.then(html => {
							this.saveStatus = 'Стиль «' + preset.name + '» применен ✓';
							const banner = document.getElementById('theme-rollback-banner');
							if (banner) {
								banner.innerHTML = html;
							}
							setTimeout(() => { this.saveStatus = ''; }, 4000);
						})
						.catch(() => {
							this.saveStatus = 'Ошибка применения';
						});
				},
				sendFlavorUpdate(flv) {
					this.flavorPreset = flv;
					const frame = document.getElementById('preview-canvas');
					if (frame && frame.contentWindow) {
						frame.contentWindow.postMessage({ type: 'SITE_FLAVOR_UPDATE', flavor: flv }, window.location.origin);
					}
				},
				sendFontUpdate(fnt) {
					this.fontPreset = fnt;
					const frame = document.getElementById('preview-canvas');
					if (frame && frame.contentWindow) {
						frame.contentWindow.postMessage({ type: 'SITE_FONT_UPDATE', font: fnt }, window.location.origin);
					}
				},
				toggleGrayscale() {
					this.isGrayscale = !this.isGrayscale;
					const frame = document.getElementById('preview-canvas');
					if (frame && frame.contentWindow) {
						frame.contentWindow.postMessage({ type: 'SITE_GRAYSCALE_UPDATE', enabled: this.isGrayscale }, window.location.origin);
					}
				},
				copyHex(hex, step) {
					if (navigator && navigator.clipboard) {
						navigator.clipboard.writeText(hex);
						this.copiedStep = step;
						setTimeout(() => { if (this.copiedStep === step) this.copiedStep = ''; }, 1600);
					}
				},
				updateScale() {
					if (!window.SiteOklchGuard) return;
					var rgb = window.SiteOklchGuard.hexToRgb(this.tokens.accent || '#2563eb');
					var oklch = window.SiteOklchGuard.rgbToOklch(rgb.r, rgb.g, rgb.b);
					this.accentScale = window.SiteOklchGuard.generateScale(oklch.h, oklch.c);
				},
				getOnAccentContrast() {
					if (!window.SiteOklchGuard) return { pass: true, ratio: 7.0, label: 'AAA', textColor: '#ffffff' };
					var onColor = window.SiteOklchGuard.getOnColor(this.tokens.accent);
					var lumAccent = window.SiteOklchGuard.getLuminanceFromHex(this.tokens.accent);
					var lumText = window.SiteOklchGuard.getLuminanceFromHex(onColor);
					var r = window.SiteOklchGuard.calcRatio(lumAccent, lumText);
					var rounded = Math.round(r * 10) / 10;
					return {
						ratio: rounded,
						pass: rounded >= 4.5,
						label: rounded >= 7.0 ? 'AAA' : (rounded >= 4.5 ? 'AA' : 'Fail'),
						textColor: onColor
					};
				},
				applyHarmony(mode) {
					this.harmonyPreset = mode;
					this.generate603010(this.tokens.accent);
				},
				setNeutralTemp(temp) {
					this.neutralTemp = temp;
					this.generate603010(this.tokens.accent);
				},
				getRoleContrast(role) {
					if (!window.SiteOklchGuard) return { ratio: 4.5, pass: true, label: 'AA' };
					var hex = this.tokens[role] || '#000000';
					var lum = window.SiteOklchGuard.getLuminanceFromHex(hex);
					var compareHex = role === 'surface' ? (this.tokens.primary || '#000000') : (this.tokens.surface || '#ffffff');
					var bgLum = window.SiteOklchGuard.getLuminanceFromHex(compareHex);
					var r = window.SiteOklchGuard.calcRatio(lum, bgLum);
					var rounded = Math.round(r * 10) / 10;
					var target = (role === 'accent') ? 3.0 : 4.5;
					var aaaTarget = (role === 'accent') ? 4.5 : 7.0;
					return {
						ratio: rounded,
						pass: rounded >= target,
						label: rounded >= aaaTarget ? 'AAA' : (rounded >= target ? 'AA' : 'Fail')
					};
				},
				applyRoleHex(role, hex) {
					if (!hex) return;
					hex = hex.trim();
					if (!hex.startsWith('#')) hex = '#' + hex;
					if (hex.length !== 7) return;
					this.tokens[role] = hex;
					var key = role === 'primary' ? '--color-primary' : (role === 'accent' ? '--color-accent' : '--color-surface');
					this.sendTokenUpdate(key, hex);
					if (this.inspectRole === role) {
						this.syncFromHex(hex);
					}
				},
				async pickEyeDropper(role) {
					if (window.EyeDropper) {
						try {
							const eyeDropper = new window.EyeDropper();
							const result = await eyeDropper.open();
							if (result && result.sRGBHex) {
								this.applyRoleHex(role, result.sRGBHex);
							}
						} catch (e) {}
					} else {
						const inp = document.getElementById('native-picker-' + role);
						if (inp) inp.click();
					}
				},
				toggleTuner(role) {
					if (this.activeTuner === role) {
						this.activeTuner = '';
					} else {
						this.activeTuner = role;
						this.inspectRole = role;
						this.syncFromHex(this.tokens[role]);
					}
				},
				syncFromHex(hex) {
					if (!window.SiteOklchGuard) return;
					var rgb = window.SiteOklchGuard.hexToRgb(hex);
					var oklch = window.SiteOklchGuard.rgbToOklch(rgb.r, rgb.g, rgb.b);
					this.brandHue = Math.round(oklch.h);
					this.brandChroma = Math.max(0.04, Math.min(0.24, Math.round(oklch.c * 100) / 100 || 0.15));
					this.brandLightness = Math.round(oklch.l * 100);
					this.recalculateOklch(false);
				},
				recalculateOklch(sendUpdate = false) {
					if (!window.SiteOklchGuard) return;
					var compareBg = this.inspectRole === 'surface' ? this.tokens.primary : this.tokens.surface;
					var isAccent = this.inspectRole === 'accent';
					this.safeZones = window.SiteOklchGuard.getSafeRange(this.brandHue, this.brandChroma, compareBg, isAccent ? 3.0 : 4.5, isAccent ? 4.5 : 7.0);
					this.lightnessGradient = window.SiteOklchGuard.getGradientCss(this.brandHue, this.brandChroma);
					var res = window.SiteOklchGuard.oklchToRgb(this.brandLightness / 100, this.brandChroma, this.brandHue);
					this.tokens[this.inspectRole] = res.hex;
					var bgLum = window.SiteOklchGuard.getLuminanceFromHex(compareBg);
					var ratio = window.SiteOklchGuard.calcRatio(res.lum, bgLum);
					this.contrastRatio = Math.round(ratio * 10) / 10;
					this.contrastPass = ratio >= (isAccent ? 3.0 : 4.5);
					if (sendUpdate) {
						const key = this.inspectRole === 'primary' ? '--color-primary' : (this.inspectRole === 'accent' ? '--color-accent' : '--color-surface');
						const frame = document.getElementById('preview-canvas');
						if (frame && frame.contentWindow) {
							frame.contentWindow.postMessage({ type: 'SITE_TOKEN_UPDATE', key: key, value: res.hex }, window.location.origin);
						}
						if (this.inspectRole === 'accent') {
							this.updateScale();
						}
					}
				},
				onHueChange(val) {
					this.brandHue = parseInt(val);
					this.recalculateOklch(true);
				},
				onLightnessChange(val) {
					this.brandLightness = parseInt(val);
					this.recalculateOklch(true);
				},
				snapTo(level) {
					if (!window.SiteOklchGuard) return;
					var compareBg = this.inspectRole === 'surface' ? this.tokens.primary : this.tokens.surface;
					var minRatio = (this.inspectRole === 'accent') ? (level === 'aaa' ? 4.5 : 3.0) : (level === 'aaa' ? 7.0 : 4.5);
					var res = window.SiteOklchGuard.snapToTarget(this.brandHue, this.brandChroma, compareBg, level, minRatio);
					if (res) {
						this.brandLightness = Math.round(res.l * 100);
						this.recalculateOklch(true);
					}
				},
				setInspectRole(role) {
					this.inspectRole = role;
					this.activeTuner = role;
					this.syncFromHex(this.tokens[role]);
				},
				autoFixRole(role) {
					this.inspectRole = role;
					this.activeTuner = role;
					this.syncFromHex(this.tokens[role]);
					this.snapTo('aa');
				},
				autoFixContrast() {
					this.snapTo('aa');
				},
				generate603010(seed) {
					if (!seed) return;
					this.tokens.accent = seed;
					if (window.SiteOklchGuard) {
						const rgb = window.SiteOklchGuard.hexToRgb(seed);
						const oklch = window.SiteOklchGuard.rgbToOklch(rgb.r, rgb.g, rgb.b);
						const h = oklch.h;
						const isDarkTheme = this.themePreset === 'main-night';

						// 1. Harmonies are only a start (угол hue для текста)
						let textHue = h;
						if (this.harmonyPreset === 'complementary') textHue = (h + 180) % 360;
						else if (this.harmonyPreset === 'analogous') textHue = (h + 30) % 360;
						else if (this.harmonyPreset === 'split') textHue = (h + 150) % 360;
						else if (this.harmonyPreset === 'triadic') textHue = (h + 120) % 360;

						// 2. Neutrals with a temperature (угол и примесь для фона)
						let bgHue = h;
						let bgChroma = 0.008;
						let textChroma = 0.035; // One Loud Color: умеренная насыщенность текста
						if (this.neutralTemp === 'clean') {
							bgChroma = 0.0;
							textChroma = 0.0;
						} else if (this.neutralTemp === 'warm') {
							bgHue = 65;
							bgChroma = 0.012;
						} else if (this.neutralTemp === 'cool') {
							bgHue = 220;
							bgChroma = 0.012;
						}

						if (isDarkTheme) {
							// Темная тема: глубокий брендовый фон и светлый читаемый текст
							const bgRes = window.SiteOklchGuard.oklchToRgb(0.12, Math.max(0.01, bgChroma * 2), bgHue);
							const primRes = window.SiteOklchGuard.oklchToRgb(0.96, textChroma, textHue);
							this.tokens.surface = bgRes.hex;
							this.tokens.primary = primRes.hex;
						} else {
							// Светлая тема: чистый/тонированный светлый фон и глубокий читаемый текст
							const bgRes = window.SiteOklchGuard.oklchToRgb(0.985, bgChroma, bgHue);
							// Светлота 18% с тонким оттенком дает статус AAA (≥7:1)
							const primRes = window.SiteOklchGuard.oklchToRgb(0.18, textChroma, textHue);
							this.tokens.surface = bgRes.hex;
							this.tokens.primary = primRes.hex;
						}
					} else {
						this.tokens.surface = '#ffffff';
						this.tokens.primary = '#0f172a';
					}
					this.sendTokenUpdate('--color-accent', this.tokens.accent);
					this.sendTokenUpdate('--color-primary', this.tokens.primary);
					this.sendTokenUpdate('--color-surface', this.tokens.surface);
					this.updateScale();
					this.syncFromHex(this.tokens[this.inspectRole]);
				},
				saveThemeTokens() {
					var fd = new FormData();
					fd.append('theme', this.themePreset);
					fd.append('primary_color', this.tokens.primary);
					fd.append('accent_color', this.tokens.accent);
					fd.append('design_flavor', this.flavorPreset);
					fd.append('font_family', this.fontPreset);
					fd.append('background_color', this.tokens.surface);
					this.saveStatus = 'Сохранение...';
					fetch('/admin/theme/tokens', { method: 'POST', headers: getCsrfHeaders(), body: fd })
						.then(r => r.text())
						.then(() => {
							this.saveStatus = 'Сохранено в БД ✓';
							setTimeout(() => { this.saveStatus = ''; }, 3500);
						})
						.catch(() => {
							this.saveStatus = 'Ошибка сохранения';
						});
				},
				destroy() {
					this.cancelBlockDrag();
					if (this._boundMessage) {
						window.removeEventListener('message', this._boundMessage);
						this._boundMessage = null;
					}
					if (this._boundPaste) {
						window.removeEventListener('paste', this._boundPaste);
						this._boundPaste = null;
					}
					if (this.$el && this._boundPointerDown) {
						this.$el.removeEventListener('pointerdown', this._boundPointerDown);
						this._boundPointerDown = null;
					}
					if (this._resizeObserver) {
						this._resizeObserver.disconnect();
						this._resizeObserver = null;
					}
				},
				onBlockPointerDown(e) {
					if (e.button !== 0 || this._dragState) return;
					var card = e.target.closest('[data-block-item]');
					if (!card) return;
					var list = card.closest('[data-blocks-sortable]');
					if (!list || list.querySelectorAll('[data-block-item]').length < 2) return;

					var handle = e.target.closest('[data-drag-handle]');
					if (!handle) {
						if (e.pointerType !== 'mouse') return;
						if (e.target.closest('button, a, input, select, textarea, label, [popover]')) return;
					} else {
						e.preventDefault();
					}

					list.querySelectorAll('[popover]:popover-open').forEach(function(el) {
						try { el.hidePopover(); } catch (_) {}
					});

					var self = this;
					var state = {
						pointerId: e.pointerId,
						startX: e.clientX,
						startY: e.clientY,
						activationY: e.clientY,
						lastY: e.clientY,
						fromHandle: !!handle,
						card: card,
						list: list,
						scrollArea: this.$refs.blocksScrollArea || null,
						active: false,
						ghost: null,
						initialOrder: getBlockOrder(list),
						initialNodes: Array.from(list.children),
						rafId: 0
					};

					state.onMove = function(ev) { self.onBlockPointerMove(ev); };
					state.onUp = function(ev) { self.onBlockPointerUp(ev); };
					state.onCancel = function(ev) {
						if (!self._dragState || ev.pointerId !== self._dragState.pointerId) return;
						self.cancelBlockDrag();
					};
					state.onKeyDown = function(ev) {
						if (ev.key === 'Escape' && self._dragState && self._dragState.active) {
							ev.preventDefault();
							self.cancelBlockDrag();
						}
					};

					this._dragState = state;
					window.addEventListener('pointermove', state.onMove, { passive: false });
					window.addEventListener('pointerup', state.onUp);
					window.addEventListener('pointercancel', state.onCancel);
					window.addEventListener('keydown', state.onKeyDown);
				},
				onBlockPointerMove(e) {
					var state = this._dragState;
					if (!state || e.pointerId !== state.pointerId) return;
					state.lastY = e.clientY;

					if (!state.active) {
						const dx = e.clientX - state.startX;
						const dy = e.clientY - state.startY;
						const threshold = state.fromHandle ? 4 : 6;
						if (Math.hypot(dx, dy) < threshold) return;

						state.active = true;
						state.activationY = e.clientY;
						const sel = window.getSelection ? window.getSelection() : null;
						if (sel && sel.removeAllRanges) sel.removeAllRanges();
						try { state.card.setPointerCapture(state.pointerId); } catch (_) {}

						const frame = document.getElementById('preview-canvas');
						if (frame) frame.style.pointerEvents = 'none';
						document.documentElement.classList.add('admin-blocks-dragging');

						const rect = state.card.getBoundingClientRect();
						state.ghost = createDragGhost(state.card, rect);
						state.card.setAttribute('data-dragging-placeholder', 'true');
						startAutoScroll(state);
					}

					e.preventDefault();
					if (state.ghost) {
						const reducedMotion = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
						const scalePart = reducedMotion ? '' : ' scale(1.015)';
						state.ghost.style.transform = 'translate3d(0, ' + Math.round(e.clientY - state.activationY) + 'px, 0)' + scalePart;
					}
					updateDropSlot(state, e.clientY);
				},
				cleanupBlockDrag(state, restoreOriginal) {
					if (!state) return;
					window.removeEventListener('pointermove', state.onMove);
					window.removeEventListener('pointerup', state.onUp);
					window.removeEventListener('pointercancel', state.onCancel);
					window.removeEventListener('keydown', state.onKeyDown);
					if (state.rafId) {
						window.cancelAnimationFrame(state.rafId);
						state.rafId = 0;
					}
					var frame = document.getElementById('preview-canvas');
					if (frame) frame.style.pointerEvents = '';
					document.documentElement.classList.remove('admin-blocks-dragging');
					try {
						if (state.card && state.card.hasPointerCapture && state.card.hasPointerCapture(state.pointerId)) {
							state.card.releasePointerCapture(state.pointerId);
						}
					} catch (_) {}
					if (state.card) state.card.removeAttribute('data-dragging-placeholder');
					if (state.ghost && state.ghost.parentNode) state.ghost.parentNode.removeChild(state.ghost);

					if (restoreOriginal && state.list && state.initialNodes) {
						state.initialNodes.forEach(function(node) { state.list.appendChild(node); });
						refreshBlockIndices(state.list);
					}
					state.active = false;
					if (this._dragState === state) this._dragState = null;
				},
				cancelBlockDrag() {
					if (!this._dragState) return;
					var state = this._dragState;
					var wasActive = state.active;
					this.cleanupBlockDrag(state, wasActive);
				},
				onBlockPointerUp(e) {
					var state = this._dragState;
					if (!state || e.pointerId !== state.pointerId) return;
					var wasActive = state.active;
					this.cleanupBlockDrag(state, false);
					if (!wasActive) return;

					var suppressClick = function(ev) {
						ev.preventDefault();
						ev.stopPropagation();
						window.removeEventListener('click', suppressClick, true);
					};
					window.addEventListener('click', suppressClick, true);
					setTimeout(function() {
						window.removeEventListener('click', suppressClick, true);
					}, 100);

					var newOrder = getBlockOrder(state.list);
					if (newOrder.join(',') !== state.initialOrder.join(',')) {
						this.persistBlockOrder(newOrder, state.initialNodes);
					}
				},
				moveBlockByKeyboard(handleEl, delta) {
					if (!handleEl || this._dragState) return;
					var card = handleEl.closest('[data-block-item]');
					var list = card ? card.closest('[data-blocks-sortable]') : null;
					if (!card || !list) return;
					var cards = Array.from(list.querySelectorAll('[data-block-item]'));
					var idx = cards.indexOf(card);
					var targetIdx = idx + delta;
					if (idx === -1 || targetIdx < 0 || targetIdx >= cards.length) return;

					var initialNodes = Array.from(list.children);
					var blockId = card.getAttribute('data-block-id');
					if (delta < 0) {
						list.insertBefore(card, cards[targetIdx]);
					} else {
						list.insertBefore(card, cards[targetIdx].nextSibling);
					}
					refreshBlockIndices(list);
					this.persistBlockOrder(getBlockOrder(list), initialNodes, blockId);
				},
				persistBlockOrder(orderedIds, fallbackNodes, refocusBlockId) {
					var seq = ++this._reorderSeq;
					var self = this;
					this.saveStatus = '';

					fetch('/admin/blocks/reorder', {
						method: 'POST',
						headers: Object.assign({
							'Content-Type': 'application/json',
							'Accept': 'text/html',
							'HX-Request': 'true'
						}, getCsrfHeaders()),
						body: JSON.stringify({ ids: orderedIds })
					})
						.then(function(res) {
							if (!res.ok) {
								throw new Error('HTTP ' + res.status);
							}
							return res.text();
						})
						.then(function(html) {
							if (seq === self._reorderSeq && !self._dragState) {
								const container = document.getElementById('blocks-list-container');
								if (container && html) {
									container.innerHTML = html;
									if (window.htmx && typeof window.htmx.process === 'function') {
										window.htmx.process(container);
									}
									if (refocusBlockId) {
										const escapedId = (window.CSS && typeof window.CSS.escape === 'function') ? window.CSS.escape(refocusBlockId) : refocusBlockId;
										const nextHandle = container.querySelector('[data-block-id="' + escapedId + '"] [data-drag-handle]');
										if (nextHandle && typeof nextHandle.focus === 'function') {
											nextHandle.focus();
										}
									}
								}
							}
							self.refreshCanvas();
							window.dispatchEvent(new CustomEvent('admin-toast', {
								detail: { message: 'Порядок секций сохранён', tone: 'success' }
							}));
						})
						.catch(function() {
							if (seq === self._reorderSeq && !self._dragState && fallbackNodes) {
								const list = document.getElementById('blocks-sortable-list');
								if (list) {
									fallbackNodes.forEach(function(node) { list.appendChild(node); });
									refreshBlockIndices(list);
								}
							}
							self.saveStatus = 'Ошибка сохранения порядка секций';
							window.dispatchEvent(new CustomEvent('admin-toast', {
								detail: { message: 'Не удалось сохранить порядок секций', tone: 'error' }
							}));
						});
				},
				refreshCanvas() {
					const frame = document.getElementById('preview-canvas');
					if (!frame) return;
					try {
						if (frame.contentWindow && frame.contentWindow.location) {
							frame.contentWindow.location.reload();
							return;
						}
					} catch (_) {}
					frame.setAttribute('src', frame.getAttribute('src') || '/?preview=true');
				},
				...(window.SitePaletteExtractor ? window.SitePaletteExtractor.methods(getCsrfHeaders) : {})
			};
		});
	}

	document.addEventListener('alpine:init', registerBlocksEditor);
	registerBlocksEditor();
})();
