/**
 * SiteCraft OKLCH Color Space & Contrast Guard Utility
 */
window.SiteOklchGuard = window.SiteOklchGuard || {
	srgbToLinear: function(c) {
		c = Math.max(0, Math.min(1, c));
		return (c <= 0.04045) ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4);
	},
	linearToSrgb: function(c) {
		c = Math.max(0, Math.min(1, c));
		return (c <= 0.0031308) ? 12.92 * c : 1.055 * Math.pow(c, 1 / 2.4) - 0.055;
	},
	hexToRgb: function(hex) {
		if (!hex || hex.length < 7) return { r: 0, g: 0, b: 0 };
		return {
			r: parseInt(hex.slice(1, 3), 16),
			g: parseInt(hex.slice(3, 5), 16),
			b: parseInt(hex.slice(5, 7), 16)
		};
	},
	rgbToHex: function(r, g, b) {
		var toHex = function(v) {
			var s = Math.max(0, Math.min(255, Math.round(v))).toString(16);
			return s.length === 1 ? '0' + s : s;
		};
		return '#' + toHex(r) + toHex(g) + toHex(b);
	},
	rgbToOklch: function(r, g, b) {
		var rL = this.srgbToLinear(r / 255);
		var gL = this.srgbToLinear(g / 255);
		var bL = this.srgbToLinear(b / 255);

		var l = 0.4122214708 * rL + 0.5363325363 * gL + 0.0514459929 * bL;
		var m = 0.2119034982 * rL + 0.6806995451 * gL + 0.1073969566 * bL;
		var s = 0.0883024619 * rL + 0.2817188376 * gL + 0.6299787005 * bL;

		var l_ = Math.cbrt(l);
		var m_ = Math.cbrt(m);
		var s_ = Math.cbrt(s);

		var L = 0.2104542553 * l_ + 0.7936177850 * m_ - 0.0040720468 * s_;
		var a = 1.9779984951 * l_ - 2.4285922050 * m_ + 0.4505937099 * s_;
		var bO = 0.0259040371 * l_ + 0.7827717662 * m_ - 0.8086757660 * s_;

		var C = Math.sqrt(a * a + bO * bO);
		var H = (Math.atan2(bO, a) * 180 / Math.PI + 360) % 360;

		return { l: Math.max(0, Math.min(1, L)), c: C, h: H };
	},
	oklchToRgb: function(L, C, H) {
		L = Math.max(0, Math.min(1, L));
		var toLinear = function(lVal, cVal, hVal) {
			var a = cVal * Math.cos(hVal * Math.PI / 180);
			var bO = cVal * Math.sin(hVal * Math.PI / 180);
			var l_ = lVal + 0.3963377774 * a + 0.2158037573 * bO;
			var m_ = lVal - 0.1055613458 * a - 0.0638541728 * bO;
			var s_ = lVal - 0.0894841775 * a - 1.2914855480 * bO;
			var l = l_ * l_ * l_;
			var m = m_ * m_ * m_;
			var s = s_ * s_ * s_;
			return {
				rL: +4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
				gL: -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
				bL: -0.0041960863 * l - 0.7034186147 * m + 1.7076147010 * s
			};
		};
		var inGamut = function(t) {
			var eps = 0.0008;
			return t.rL >= -eps && t.rL <= (1 + eps) &&
			       t.gL >= -eps && t.gL <= (1 + eps) &&
			       t.bL >= -eps && t.bL <= (1 + eps);
		};
		let safeC = Math.max(0, C);
		let test = toLinear(L, safeC, H);
		if (!inGamut(test)) {
			let low = 0;
			let high = safeC;
			for (let iter = 0; iter < 10; iter++) {
				const mid = (low + high) / 2;
				if (inGamut(toLinear(L, mid, H))) {
					low = mid;
				} else {
					high = mid;
				}
			}
			safeC = low;
			test = toLinear(L, safeC, H);
		}
		var r = Math.round(this.linearToSrgb(test.rL) * 255);
		var g = Math.round(this.linearToSrgb(test.gL) * 255);
		var b = Math.round(this.linearToSrgb(test.bL) * 255);
		var clampedRL = Math.max(0, Math.min(1, test.rL));
		var clampedGL = Math.max(0, Math.min(1, test.gL));
		var clampedBL = Math.max(0, Math.min(1, test.bL));
		var lum = 0.2126 * clampedRL + 0.7152 * clampedGL + 0.0722 * clampedBL;

		return {
			r: r, g: g, b: b,
			hex: this.rgbToHex(r, g, b),
			lum: Math.max(0, lum),
			chroma: safeC
		};
	},
	getOnColor: function(hex) {
		var lum = this.getLuminanceFromHex(hex);
		var ratioWithDark = this.calcRatio(lum, 0.009);
		var ratioWithWhite = this.calcRatio(lum, 1.0);
		return (ratioWithDark > ratioWithWhite) ? '#0f172a' : '#ffffff';
	},
	generateScale: function(H, C) {
		var steps = [
			{ name: '50', l: 0.98 },
			{ name: '100', l: 0.95 },
			{ name: '200', l: 0.90 },
			{ name: '300', l: 0.82 },
			{ name: '400', l: 0.70 },
			{ name: '500', l: 0.58 },
			{ name: '600', l: 0.48 },
			{ name: '700', l: 0.38 },
			{ name: '800', l: 0.28 },
			{ name: '900', l: 0.18 },
			{ name: '950', l: 0.10 }
		];
		const list = [];
		for (let i = 0; i < steps.length; i++) {
			const s = steps[i];
			const res = this.oklchToRgb(s.l, C, H);
			list.push({
				name: s.name,
				lPercent: Math.round(s.l * 100),
				hex: res.hex,
				textColor: s.l > 0.65 ? '#0f172a' : '#ffffff'
			});
		}
		return list;
	},
	getLuminanceFromHex: function(hex) {
		var rgb = this.hexToRgb(hex);
		var rL = this.srgbToLinear(rgb.r / 255);
		var gL = this.srgbToLinear(rgb.g / 255);
		var bL = this.srgbToLinear(rgb.b / 255);
		return 0.2126 * rL + 0.7152 * gL + 0.0722 * bL;
	},
	calcRatio: function(lum1, lum2) {
		var max = Math.max(lum1, lum2);
		var min = Math.min(lum1, lum2);
		return (max + 0.05) / (min + 0.05);
	},
	getSafeRange: function(H, C, bgHex, minAA, minAAA) {
		var bgLum = this.getLuminanceFromHex(bgHex);
		var isLightBg = bgLum > 0.5;
		var targetAA = minAA || 4.5;
		var targetAAA = minAAA || 7.0;

		const findLForRatio = (targetRatio) => {
			let low = 0.0;
			let high = 1.0;
			for (let i = 0; i < 20; i++) {
				const mid = (low + high) / 2;
				const res = this.oklchToRgb(mid, C, H);
				const ratio = this.calcRatio(res.lum, bgLum);
				if (isLightBg) {
					if (ratio > targetRatio) low = mid;
					else high = mid;
				} else {
					if (ratio > targetRatio) high = mid;
					else low = mid;
				}
			}
			return (low + high) / 2;
		};

		var lAA = findLForRatio(targetAA);
		var lAAA = findLForRatio(targetAAA);

		return {
			isLightBg: isLightBg,
			aaPercent: Math.max(0, Math.min(100, Math.round(lAA * 100))),
			aaaPercent: Math.max(0, Math.min(100, Math.round(lAAA * 100)))
		};
	},
	getGradientCss: function(H, C) {
		const stops = [];
		for (let step = 5; step <= 95; step += 15) {
			const rgb = this.oklchToRgb(step / 100, C, H);
			stops.push(rgb.hex + ' ' + step + '%');
		}
		return 'linear-gradient(to right, #000000 0%, ' + stops.join(', ') + ', #ffffff 100%)';
	},
	snapToTarget: function(H, C, bgHex, level, minRatio) {
		var targetRatio = minRatio || (level === 'aaa' ? 7.0 : 4.5);
		var range = this.getSafeRange(H, C, bgHex, targetRatio, targetRatio);
		var targetPercent = range.aaPercent;
		if (range.isLightBg) {
			targetPercent = Math.max(5, targetPercent - 3);
		} else {
			targetPercent = Math.min(95, targetPercent + 3);
		}
		var L = targetPercent / 100;
		var rgb = this.oklchToRgb(L, C, H);
		return { l: L, hex: rgb.hex };
	}
};
