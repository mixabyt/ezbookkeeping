// fork: amounts of assets (more than 2 stored decimals)
import { afterEach, describe, expect, it } from 'vitest';

import { type NumberFormatOptions, NumeralSystem, DigitGroupingType } from '@/core/numeral.ts';
import { parseAmount, formatAmount, parseBigDecimal } from '@/lib/numeral.ts';
import { evaluateExpressionToAmount } from '@/lib/evaluator.ts';
import {
    setAssetCurrencies,
    clearAssetCurrencies,
    getAmountDecimals,
    getAmountScale,
    isAssetCurrency,
    isAssetRatesStale,
    setAssetRatesMaxAgeMinutes
} from '@/lib/assets.ts';
import { markSubAccountToggleClick, SUB_ACCOUNT_TOGGLE_SELECTOR } from '@/views/base/accounts/SubAccountCollapseBase.ts';

function options(amountDecimals?: number, trimTailZero?: boolean): NumberFormatOptions {
    return {
        numeralSystem: NumeralSystem.WesternArabicNumerals,
        digitGrouping: DigitGroupingType.ThousandsSeparator,
        digitGroupingSymbol: ',',
        decimalSeparator: '.',
        amountDecimals,
        trimTailZero
    };
}

afterEach(() => {
    clearAssetCurrencies();
});

describe('parseAmount with asset decimals', () => {
    it.each([
        ['0.01234567', 1234567],
        ['1', 100000000],
        ['1.5', 150000000],
        ['-0.5', -50000000],
        ['.25', 25000000],
        ['1,234.00000001', 123400000001],
        ['0.123456789', 12345678], // extra decimals are truncated
        ['2.', 200000000]
    ])('parses %j with 8 decimals', (text, expected) => {
        expect(parseAmount(text, options(8))).toBe(expected);
    });

    it('keeps 2 decimals for fiat', () => {
        expect(parseAmount('12.345', options(2))).toBe(1234);
        expect(parseAmount('12.345', options())).toBe(1234);
    });
});

describe('formatAmount with asset decimals', () => {
    it.each([
        [1234567, '0.01234567'],
        [100000000, '1.00'],
        [150000000, '1.50'],
        [123456789012, '1,234.56789012'],
        [-50000000, '-0.50'],
        [1, '0.00000001'],
        [0, '0.00']
    ])('formats %j with 8 decimals', (value, expected) => {
        expect(formatAmount(parseBigDecimal(value), options(8))).toBe(expected);
    });

    it('trims to integer with trimTailZero', () => {
        expect(formatAmount(parseBigDecimal(300000000), options(8, true))).toBe('3');
        expect(formatAmount(parseBigDecimal(30000), options(4, true))).toBe('3');
        expect(formatAmount(parseBigDecimal(35000), options(4, true))).toBe('3.5');
    });

    it('round-trips quantities', () => {
        for (const text of ['0.01234567', '3.1416', '25.00000001', '0.00000001']) {
            const stored = parseAmount(text, options(8));
            expect(parseAmount(formatAmount(parseBigDecimal(stored), options(8)), options(8))).toBe(stored);
        }
    });
});

describe('asset registry', () => {
    it('gives decimals and scale per currency', () => {
        setAssetCurrencies([
            { symbol: 'BTC', type: 'crypto', name: 'Bitcoin', decimals: 8 },
            { symbol: 'AAPL', type: 'stock', name: '', decimals: 4 }
        ]);

        expect(isAssetCurrency('BTC')).toBe(true);
        expect(isAssetCurrency('UAH')).toBe(false);
        expect(getAmountDecimals('BTC')).toBe(8);
        expect(getAmountDecimals('AAPL')).toBe(4);
        expect(getAmountDecimals('UAH')).toBe(2);
        expect(getAmountDecimals(undefined)).toBe(2);
        expect(getAmountScale('BTC')).toBe(1000000);
        expect(getAmountScale('AAPL')).toBe(100);
        expect(getAmountScale('USD')).toBe(1);
    });

    it('ignores broken entries', () => {
        setAssetCurrencies([
            { symbol: 'BAD', type: 'crypto', name: '', decimals: 1 },
            { symbol: '', type: 'crypto', name: '', decimals: 8 }
        ]);

        expect(isAssetCurrency('BAD')).toBe(false);
    });

    it('marks cached rates stale only while there are assets', () => {
        setAssetRatesMaxAgeMinutes(15);
        expect(isAssetRatesStale(1000, 1000 + 3600)).toBe(false);

        setAssetCurrencies([{ symbol: 'BTC', type: 'crypto', name: '', decimals: 8 }]);
        expect(isAssetRatesStale(1000, 1000 + 14 * 60)).toBe(false);
        expect(isAssetRatesStale(1000, 1000 + 15 * 60)).toBe(true);
        expect(isAssetRatesStale(undefined, 1000)).toBe(true);
    });
});

describe('evaluateExpressionToAmount with asset scale', () => {
    it('scales the result', () => {
        expect(evaluateExpressionToAmount('0.01+0.002', 1000000)?.toString()).toBe('1200000');
        expect(evaluateExpressionToAmount('1.5')?.toString()).toBe('150');
    });
});

describe('sub-account toggle click guard', () => {
    function target(insideToggle: boolean) {
        return { closest: (selector: string) => (insideToggle && selector === SUB_ACCOUNT_TOGGLE_SELECTOR ? {} : null) };
    }

    it('stops the framework7 router for a click on the toggle', () => {
        const e: { target: unknown, preventF7Router?: boolean } = { target: target(true) };
        expect(markSubAccountToggleClick(e)).toBe(true);
        expect(e.preventF7Router).toBe(true);
    });

    it('leaves other clicks alone', () => {
        const row: { target: unknown, preventF7Router?: boolean } = { target: target(false) };
        expect(markSubAccountToggleClick(row)).toBe(false);
        expect(row.preventF7Router).toBeUndefined();

        const text: { target: unknown, preventF7Router?: boolean } = { target: { nodeType: 3 } };
        expect(markSubAccountToggleClick(text)).toBe(false);
        expect(markSubAccountToggleClick({ target: null })).toBe(false);
    });
});
