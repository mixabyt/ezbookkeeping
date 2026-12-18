// Fork: parsing and formatting of amounts with more than 2 stored decimals (assets, see lib/assets.ts).
// The upstream parseAmount / formatAmount delegate here when options.amountDecimals > 2.

import {
    type BigDecimal,
    type NumberFormatOptions,
    NumeralSystem,
    DecimalSeparator,
    DigitGroupingSymbol
} from '@/core/numeral.ts';

import { DEFAULT_DECIMAL_NUMBER_COUNT } from '@/consts/numeral.ts';

import { removeAll } from './common.ts';

// parses "0.01234567" with 8 amount decimals into 1234567; extra decimals are truncated
export function parseAssetAmount(str: string, amountDecimals: number, options: NumberFormatOptions): number {
    if (!str) {
        return 0;
    }

    const negative = str.charAt(0) === '-';

    if (negative) {
        str = str.substring(1);
    }

    if (!str) {
        return 0;
    }

    const sign = negative ? -1 : 1;
    const numeralSystem = options.numeralSystem || NumeralSystem.Default;
    const decimalSeparator = options.decimalSeparator || DecimalSeparator.Default.symbol;
    const digitGroupingSymbol = options.digitGroupingSymbol || DigitGroupingSymbol.Default.symbol;
    const factor = 10 ** amountDecimals;

    if (str.indexOf(digitGroupingSymbol) >= 0) {
        str = removeAll(str, digitGroupingSymbol);
    }

    const decimalSeparatorPos = str.indexOf(decimalSeparator);

    if (decimalSeparatorPos < 0) {
        return sign * numeralSystem.parseInt(str) * factor;
    }

    const integer = decimalSeparatorPos === 0 ? 0 : numeralSystem.parseInt(str.substring(0, decimalSeparatorPos));
    let decimals = str.substring(decimalSeparatorPos + 1).substring(0, amountDecimals);

    if (!decimals) {
        return sign * integer * factor;
    }

    while (decimals.length < amountDecimals) {
        decimals = decimals + numeralSystem.digitZero;
    }

    return sign * (integer * factor + numeralSystem.parseInt(decimals));
}

// formats 1234567 with 8 amount decimals as "0.01234567"; trailing zeros are trimmed down to
// 2 decimals ("1.50" BTC), or to none with trimTailZero
export function formatAssetAmount(value: BigDecimal, amountDecimals: number, options: NumberFormatOptions): string {
    const numeralSystem = options.numeralSystem || NumeralSystem.Default;
    let textualNumber = numeralSystem.formatBigDecimal(value.truncate());

    if (!textualNumber) {
        return textualNumber;
    }

    const negative = textualNumber.charAt(0) === '-';

    if (negative) {
        textualNumber = textualNumber.substring(1);
    }

    while (textualNumber.length <= amountDecimals) {
        textualNumber = numeralSystem.digitZero + textualNumber;
    }

    let integer = textualNumber.substring(0, textualNumber.length - amountDecimals);
    let decimals = textualNumber.substring(textualNumber.length - amountDecimals);
    const minDecimals = options.trimTailZero ? 0 : DEFAULT_DECIMAL_NUMBER_COUNT;

    while (decimals.length > minDecimals && decimals.charAt(decimals.length - 1) === numeralSystem.digitZero) {
        decimals = decimals.substring(0, decimals.length - 1);
    }

    const digitGroupingSymbol = options.digitGroupingSymbol || DigitGroupingSymbol.Default.symbol;
    const decimalSeparator = options.decimalSeparator || DecimalSeparator.Default.symbol;

    if (integer && integer.length > 1 && options.digitGrouping) {
        integer = options.digitGrouping.format(integer.split(''), digitGroupingSymbol);
    }

    const result = decimals ? `${integer}${decimalSeparator}${decimals}` : integer;

    return negative ? `-${result}` : result;
}
