// fork: bank sync (monobank webhook) api models, mirror pkg/models/bank_sync.go

export type BankSyncSource = 'mono' | 'privat';
export type BankSyncDirection = 'expense' | 'income';
export type BankSyncMappingMode = 'mcc' | 'merchant' | 'manual';
export type BankSyncJobStatus = 'pending' | 'waiting_mapping' | 'needs_review' | 'done' | 'failed' | 'skipped';
export type BankSyncSuggestionSource = 'merchant_rule' | 'mcc_rule' | 'history';

export const BANK_SYNC_MAPPING_MODES: BankSyncMappingMode[] = ['mcc', 'merchant', 'manual'];

export interface BankSyncSettingsResponse {
    readonly enabled: boolean;
    readonly mappingMode: BankSyncMappingMode;
    readonly webhookUrl: string;
    readonly monoWebhookRegisteredTime: number;
}

export interface BankSyncJobInfoResponse {
    readonly id: string;
    readonly source: BankSyncSource;
    readonly bankAccountId: string;
    readonly time: number;
    readonly amount: number;
    readonly mcc: number;
    readonly description: string;
    readonly hold: boolean;
    readonly direction: BankSyncDirection;
    readonly status: BankSyncJobStatus;
    readonly lastError: string;
    readonly accountId: string;
    readonly suggestedCategoryId: string;
    readonly suggestionSource?: BankSyncSuggestionSource;
}

export interface BankSyncWaitingAccountResponse {
    readonly source: BankSyncSource;
    readonly bankAccountId: string;
    readonly waitingJobs: number;
    readonly sampleDesc: string;
}

export interface BankSyncWaitingMerchantResponse {
    readonly mcc: number;
    readonly direction: BankSyncDirection;
    readonly description: string;
    readonly waitingJobs: number;
}

export interface BankSyncUnmappedKeyResponse {
    readonly source: BankSyncSource;
    readonly keyType: 'mcc' | 'bank_category';
    readonly key: string;
    readonly direction: BankSyncDirection;
    readonly sampleDesc: string;
    readonly hits: number;
    readonly waitingJobs: number;
    readonly lastSeenTime: number;
    readonly resolved: boolean;
}

export interface BankSyncPendingResponse {
    readonly mappingMode: BankSyncMappingMode;
    readonly accounts: BankSyncWaitingAccountResponse[];
    readonly merchants: BankSyncWaitingMerchantResponse[];
    readonly mccKeys: BankSyncUnmappedKeyResponse[];
    readonly review: BankSyncJobInfoResponse[];
    readonly failed: BankSyncJobInfoResponse[];
}

export interface BankSyncPendingCountResponse {
    readonly waitingMapping: number;
    readonly needsReview: number;
    readonly failed: number;
}

export interface BankSyncMccRuleInfoResponse {
    readonly id: string;
    readonly mccFrom: number;
    readonly mccTo: number;
    readonly direction: BankSyncDirection;
    readonly priority: number;
    readonly categoryId: string;
    readonly enabled: boolean;
    readonly note: string;
}

export interface BankSyncMerchantRuleInfoResponse {
    readonly id: string;
    readonly mcc: number;
    readonly direction: BankSyncDirection;
    readonly description: string;
    readonly categoryId: string;
    readonly enabled: boolean;
}

export interface BankSyncAccountMappingInfoResponse {
    readonly source: BankSyncSource;
    readonly bankAccountId: string;
    readonly accountId: string;
    readonly name: string;
}

export interface BankSyncQueuedResponse {
    readonly queued: number;
}

export interface BankSyncSkipResponse {
    readonly skipped: number;
    readonly requested: number;
}

export interface BankSyncSettingsUpdateRequest {
    readonly mappingMode: BankSyncMappingMode;
}

export interface BankSyncMonoWebhookRegisterRequest {
    readonly token: string;
}

export interface BankSyncMccRuleCreateRequest {
    readonly mccFrom: number;
    readonly mccTo: number;
    readonly direction: BankSyncDirection;
    readonly categoryId: string;
    readonly priority?: number;
    readonly note?: string;
}

export interface BankSyncMccRuleModifyRequest {
    readonly id: string;
    readonly categoryId: string;
    readonly enabled: boolean;
    readonly note: string;
}

export interface BankSyncMerchantRuleCreateRequest {
    readonly mcc: number;
    readonly direction: BankSyncDirection;
    readonly description: string;
    readonly categoryId: string;
    readonly applyToMcc: boolean;
}

export interface BankSyncMerchantRuleModifyRequest {
    readonly id: string;
    readonly categoryId: string;
    readonly enabled: boolean;
}

export interface BankSyncAccountMappingSaveRequest {
    readonly source: BankSyncSource;
    readonly bankAccountId: string;
    readonly accountId: string;
    readonly name: string;
}

export interface BankSyncJobConfirmRequest {
    readonly id: string;
    readonly categoryId: string;
}

export interface BankSyncJobIdsRequest {
    readonly ids: string[];
}
