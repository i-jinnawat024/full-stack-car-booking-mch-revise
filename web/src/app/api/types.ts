// Friendly names for the types generated from ../openapi.yaml (see `npm run api:types`).
// Do not hand-write API shapes anywhere else: add an alias here instead.
import type { components } from './schema';

type Schemas = components['schemas'];

export type Me = Schemas['Me'];
export type User = Schemas['User'];
export type Role = Schemas['Role'];
export type Problem = Schemas['Problem'];
export type ErrorCode = Schemas['ErrorCode'];
export type FieldError = Schemas['FieldError'];
export type BookingStatus = Schemas['BookingStatus'];
export type BookingAction = Schemas['BookingAction'];
export type BookingSummary = Schemas['BookingSummary'];
export type BookingPage = Schemas['BookingPage'];
export type Dashboard = Schemas['Dashboard'];
export type Booking = Schemas['Booking'];
export type BookingDetail = Schemas['BookingDetail'];
export type BookingEvent = Schemas['BookingEvent'];
export type BookingEventType = Schemas['BookingEventType'];
export type BookingCreate = Schemas['BookingCreate'];
export type BookingChanges = Schemas['BookingChanges'];
export type OvertimeCompensation = Schemas['OvertimeCompensation'];
export type AssignmentOptions = Schemas['AssignmentOptions'];
export type AssignRequest = Schemas['AssignRequest'];
export type CompleteRequest = Schemas['CompleteRequest'];
export type BookingSettings = Schemas['BookingSettings'];
export type ResourceConflict = Schemas['ResourceConflict'];
export type CalendarEvent = Schemas['CalendarEvent'];
export type Vehicle = Schemas['Vehicle'];
export type VehicleStatus = Schemas['VehicleStatus'];
export type VehicleCreate = Schemas['VehicleCreate'];
export type VehicleUpdate = Schemas['VehicleUpdate'];
export type UserCreate = Schemas['UserCreate'];
export type UserUpdate = Schemas['UserUpdate'];
export type UserPage = Schemas['UserPage'];
export type Organization = Schemas['Organization'];
export type OrganizationInput = Schemas['OrganizationInput'];
export type LoginRequest = Schemas['LoginRequest'];
export type ChangePasswordRequest = Schemas['ChangePasswordRequest'];

export const API_BASE = '/api/v1';
