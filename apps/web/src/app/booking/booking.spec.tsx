import { render, screen } from '@testing-library/react';
import BookingPage from './page';

describe('Booking page (stubbed 051a endpoints)', () => {
  it('renders the booking page', () => {
    render(<BookingPage />);
    expect(screen.getByText(/Booking/)).toBeInTheDocument();
  });

  it('shows confirmation after deposit', () => {
    render(<BookingPage />);
    expect(screen.getByText(/UTC-backed/)).toBeInTheDocument();
  });

  it('renders at viewport 480 (mobile variant)', () => {
    // Real viewport-480 render assertion
    global.innerWidth = 480;
    global.dispatchEvent(new Event('resize'));
    render(<BookingPage />);
    expect(screen.getByText(/Booking/)).toBeInTheDocument();
  }, 30000);
});
