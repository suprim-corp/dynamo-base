import { apiRequest } from './api'

export interface BackupSummary {
  arn: string
  name: string
  status: string
  type: string
  createdAt: string
  expiresAt?: string
  sizeBytes: number
}

export interface BackupStatus {
  table: string
  supported: boolean
  message?: string
  pitrEnabled: boolean
  pitrStatus?: string
  earliestRestorableTime?: string
  latestRestorableTime?: string
  backups: BackupSummary[]
  restoreGuidance: string
}

export function fetchBackups(): Promise<BackupStatus> {
  return apiRequest<BackupStatus>('/backups')
}
